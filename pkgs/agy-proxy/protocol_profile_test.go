package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestCLI1522ObservedProfile(t *testing.T) {
	data, err := os.ReadFile("testdata/cli-1.5.22.json")
	if err != nil {
		t.Fatal(err)
	}
	var profile struct {
		Version  string `json:"cli_version"`
		Mock     bool   `json:"mock_only"`
		Requests map[string]struct {
			UserAgent    string            `json:"user_agent"`
			QuotaProject *string           `json:"quota_project"`
			Envelope     map[string]string `json:"envelope"`
			Config       json.RawMessage   `json:"generation_config"`
		} `json:"requests"`
	}
	if err := json.Unmarshal(data, &profile); err != nil || !profile.Mock || profile.Version != "1.5.22" {
		t.Fatalf("invalid offline observation: %v", err)
	}
	for path, observed := range profile.Requests {
		if observed.QuotaProject != nil {
			t.Fatalf("consumer fixture must not inject a caller-owned quota project: %s", path)
		}
	}
	generation := profile.Requests["/v1internal:streamGenerateContent?alt=sse"]
	if generation.UserAgent == "" || defaultUserAgent != generation.UserAgent {
		t.Fatal("default UA differs from the observed version/build/platform profile")
	}
	body := chatRaw(map[string]any{
		"contents":         []any{map[string]any{"role": "user", "parts": []any{map[string]string{"text": "test"}}}},
		"generationConfig": generation.Config,
	})
	envelope, err := buildEnvelope(body, generation.Envelope["model"], generation.Envelope["project"], "", "")
	if err != nil {
		t.Fatal(err)
	}
	var outer map[string]json.RawMessage
	if json.Unmarshal(envelope, &outer) != nil {
		t.Fatal("invalid envelope")
	}
	for name, want := range generation.Envelope {
		var got string
		if json.Unmarshal(outer[name], &got) != nil || got != want {
			t.Errorf("envelope %s = %s, want %q", name, outer[name], want)
		}
	}
	var inner map[string]json.RawMessage
	if json.Unmarshal(outer["request"], &inner) != nil || !sameChatJSON(inner["generationConfig"], generation.Config) {
		t.Fatal("native generation controls changed")
	}
	if _, exists := inner["systemInstruction"]; exists {
		t.Fatal("official identity/prompt must not be injected by the adapter")
	}
}

func TestConsumerRoutesNeverSendQuotaProjectHeader(t *testing.T) {
	for _, route := range []struct {
		method, path, body string
	}{
		{"GET", "/v1beta/models", ""},
		{"GET", "/v1/models", ""},
		{"GET", "/quota", ""},
		{"POST", "/v1beta/models/gemini-test:generateContent", `{"contents":[{"role":"user","parts":[{"text":"hi"}]}]}`},
		{"POST", "/v1beta/models/gemini-test:streamGenerateContent?alt=sse", `{"contents":[]}`},
		{"POST", "/v1beta/models/gemini-test:countTokens", `{"contents":[{"role":"user","parts":[{"text":"hi"}]}]}`},
		{"POST", "/v1/chat/completions", `{"model":"gemini-test","messages":[{"role":"user","content":"hi"}]}`},
		{"POST", "/v1/responses", `{"model":"gemini-test","input":"hi","store":false}`},
		{"POST", "/v1/images/generations", mediaImageJSON},
		{"POST", "/v1/images/edits", ""},
		{"POST", "/v1/audio/transcriptions", ""},
		{"POST", "/v1/audio/translations", ""},
	} {
		t.Run(route.path, func(t *testing.T) {
			var calls atomic.Int32
			p := testProxy(t, func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if r.Header.Get("X-Goog-User-Project") != "" || r.Header.Get("User-Agent") != defaultUserAgent || r.Header.Get("Authorization") != "Bearer account-token" {
					t.Error("consumer requests must not infer a quota project or forward caller headers")
				}
				w.WriteHeader(403)
				_, _ = io.WriteString(w, `{"error":{"status":"PERMISSION_DENIED"}}`)
			}, fixedCredentials{credential{AccessToken: "account-token", Project: "aicode-consumers"}})
			p.openaiCompat = true
			var body io.Reader = strings.NewReader(route.body)
			contentType := "application/json"
			if route.path == "/v1/images/edits" {
				contentType, body = mediaForm(t, mediaField("model", "gemini-test-image"), mediaField("prompt", "edit"), mediaTestPart{name: "image", filename: "test.png", mime: "image/png", data: mediaPNGBytes(t)})
			} else if strings.HasPrefix(route.path, "/v1/audio/") {
				contentType, body = mediaForm(t, mediaField("model", "gemini-test"), mediaTestPart{name: "file", filename: "test.wav", mime: "audio/wav", data: mediaWAV()})
			}
			r := httptest.NewRequest(route.method, route.path, body)
			r.Header.Set("Authorization", "Bearer "+testKey)
			r.Header.Set("Content-Type", contentType)
			r.Header.Set("X-Goog-User-Project", "caller-project-never-forwarded")
			w := httptest.NewRecorder()
			p.ServeHTTP(w, r)
			wantStatus := 403
			if route.path == "/quota" {
				wantStatus = 200 // Per-account failures are inside the quota response.
			}
			if calls.Load() != 1 || w.Code != wantStatus {
				t.Fatalf("got status %d, upstream calls %d: %s", w.Code, calls.Load(), w.Body.String())
			}
		})
	}
}

func TestForbiddenAndRateLimitedRequestsAreNeverReplayed(t *testing.T) {
	for _, rejection := range []struct {
		name, body string
		status     int
	}{
		{"suspension", `{"error":{"status":"PERMISSION_DENIED","details":[{"@type":"type.googleapis.com/google.rpc.ErrorInfo","reason":"TOS_VIOLATION"}]}}`, 403},
		{"billing action link", `{"error":{"status":"PERMISSION_DENIED","details":[{"@type":"type.googleapis.com/google.rpc.Help","links":[{"description":"Billing action required","url":"https://example.invalid/billing"}]}]}}`, 403},
		{"ordinary forbidden", `{"error":{"status":"PERMISSION_DENIED"}}`, 403},
		{"unauthorized", `{"error":{"status":"UNAUTHENTICATED"}}`, 401},
		{"rate limited", `{"error":{"status":"RESOURCE_EXHAUSTED"}}`, 429},
	} {
		for _, route := range []struct{ path, body string }{
			{"/v1beta/models/gemini-test:generateContent", `{"contents":[]}`},
			{"/v1/chat/completions", `{"model":"gemini-test","messages":[{"role":"user","content":"hi"}]}`},
			{"/v1/responses", `{"model":"gemini-test","input":"hi","store":false}`},
		} {
			t.Run(rejection.name+route.path, func(t *testing.T) {
				var calls atomic.Int32
				p := testProxy(t, func(w http.ResponseWriter, r *http.Request) {
					calls.Add(1)
					if r.Header.Get("Authorization") != "Bearer first-token" {
						t.Error("request failed over to a different account")
					}
					w.Header().Set("Content-Type", "application/json")
					w.Header().Set("Retry-After", "17")
					w.WriteHeader(rejection.status)
					_, _ = io.WriteString(w, rejection.body)
				}, nil)
				p.openaiCompat = true
				p.accounts = newPool()
				for _, name := range []string{"first", "second"} {
					p.accounts.byName[name] = &account{name: name,
						source:  fixedCredentials{credential{AccessToken: name + "-token", Project: name + "-project"}},
						catalog: map[string]bool{"gemini-test": true}, catalogAt: time.Now()}
				}
				p.accounts.names = []string{"first", "second"}
				p.accounts.sessions["stable-session"] = binding{name: "first", last: time.Now()}
				rounds := 1
				if rejection.status == 403 {
					rounds = 2 // Neither an appeal nor a billing link is a routing signal.
				}
				for i := 1; i <= rounds; i++ {
					r := httptest.NewRequest("POST", route.path, strings.NewReader(route.body))
					r.Header.Set("Authorization", "Bearer "+testKey)
					r.Header.Set("X-Agy-Session-Id", "stable-session")
					w := httptest.NewRecorder()
					p.ServeHTTP(w, r)
					if w.Code != rejection.status || calls.Load() != int32(i) || w.Header().Get("Retry-After") != "17" {
						t.Fatalf("rejection changed or request replayed: %d, %d calls, %s", w.Code, calls.Load(), w.Body.String())
					}
					var got map[string]json.RawMessage
					if json.Unmarshal(w.Body.Bytes(), &got) != nil {
						t.Fatal("invalid error JSON")
					}
					original := w.Body.Bytes()
					if !strings.HasPrefix(route.path, "/v1beta/") {
						var fields map[string]json.RawMessage
						_ = json.Unmarshal(got["error"], &fields)
						original = fields["details"]
					}
					if !sameChatJSON(original, []byte(rejection.body)) {
						t.Fatal("upstream suspension/action/quota details were lost")
					}
				}
				if rejection.status == 403 && len(p.accounts.byName["first"].limitedUntil) != 0 {
					t.Fatal("403 must not create a rate-limit cooldown")
				}
			})
		}
	}
}

func TestConsumerDiscoveryKeepsCodeAssistProjectOutOfBillingHeader(t *testing.T) {
	var calls atomic.Int32
	p := testProxy(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get("X-Goog-User-Project") != "" {
			w.WriteHeader(403)
			_, _ = io.WriteString(w, `{"error":{"status":"PERMISSION_DENIED","details":[{"reason":"USER_PROJECT_DENIED"}]}}`)
			return
		}
		switch r.URL.Path {
		case "/v1internal:loadCodeAssist":
			_, _ = io.WriteString(w, `{"cloudaicompanionProject":"aicode-consumers"}`)
		case "/v1internal:fetchAvailableModels":
			var body map[string]string
			if json.NewDecoder(r.Body).Decode(&body) != nil || body["project"] != "aicode-consumers" {
				t.Error("the Code Assist project must still be present in the request body")
			}
			_, _ = io.WriteString(w, `{"models":{"gemini-test":{"displayName":"test"}}}`)
		default:
			t.Error("unexpected project-discovery request")
		}
	}, fixedCredentials{credential{AccessToken: "consumer-token"}})
	w := request(p, "GET", "/v1beta/models", "")
	if w.Code != 200 || calls.Load() != 2 || !strings.Contains(w.Body.String(), "models/gemini-test") {
		t.Fatalf("consumer discovery failed: HTTP %d, %d calls: %s", w.Code, calls.Load(), w.Body.String())
	}
}

func TestObservedProfileFixtureDoesNotContainPromptsOrTokens(t *testing.T) {
	data, err := os.ReadFile("testdata/cli-1.5.22.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"offline-synthetic-token", "Authorization", "parametersJsonSchema", "You are"} {
		if bytes.Contains(data, []byte(forbidden)) {
			t.Fatalf("observation retained more than protocol metadata: %q", forbidden)
		}
	}
	var profile map[string]any
	if json.Unmarshal(data, &profile) != nil || profile["mock_only"] != true {
		t.Fatal("fixture must remain an explicitly synthetic observation")
	}
}

func TestCumulativeUsageSnapshotsAreNotSummed(t *testing.T) {
	stream := chatTestSSE(
		`{"response":{"candidates":[{"content":{"role":"model","parts":[{"text":"hi"}]}}],"usageMetadata":{"promptTokenCount":100,"cachedContentTokenCount":80,"candidatesTokenCount":2,"thoughtsTokenCount":1,"totalTokenCount":103}}}`,
		`{"response":{"candidates":[{"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":100,"cachedContentTokenCount":80,"candidatesTokenCount":5,"thoughtsTokenCount":3,"totalTokenCount":108}}}`,
	)
	var out bytes.Buffer
	if err := convertChatStream(&out, strings.NewReader(stream), "gemini-test", "id", 1, true, nil); err != nil {
		t.Fatal(err)
	}
	frames := chatTestFrames(t, out.String())
	usage := chatTestMap(frames[len(frames)-1]["usage"])
	if usage["prompt_tokens"] != float64(100) || usage["completion_tokens"] != float64(8) || usage["total_tokens"] != float64(108) || chatTestMap(usage["prompt_tokens_details"])["cached_tokens"] != float64(80) {
		t.Fatalf("cumulative snapshots were added rather than replaced: %v", usage)
	}
}

func TestContentlessSafetyStreamTerminatesWithoutRetrySignal(t *testing.T) {
	var out bytes.Buffer
	stream := chatTestSSE(`{"response":{"candidates":[{"index":0,"finishReason":"SAFETY"}]}}`)
	if err := convertChatStream(&out, strings.NewReader(stream), "gemini-test", "id", 1, false, nil); err != nil {
		t.Fatal(err)
	}
	finished := false
	for _, frame := range chatTestFrames(t, out.String()) {
		for _, choice := range chatTestChoices(frame) {
			if chatTestMap(choice)["finish_reason"] == "content_filter" {
				finished = true
			}
		}
	}
	if !finished || strings.Count(out.String(), "data: [DONE]") != 1 {
		t.Fatal("contentless safety response must terminate, not invite continuation")
	}
}
