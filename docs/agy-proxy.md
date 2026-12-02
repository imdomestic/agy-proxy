# agy-proxy protocol and operations

`agy-proxy` is a standalone Go program using only the standard library. It adapts an Antigravity subscription generation backend; it is not a mirror of the Google Developer API, Vertex AI, or the complete OpenAI API. Supported endpoints call a real upstream backend rather than simulating storage, cache hits, jobs, or model capabilities.

This is an independent hobby protocol integration, unaffiliated with Google, Antigravity, or OpenAI. Unofficial protocol use and subscription sharing may violate provider terms, restrict service, or result in account suspension. Use only accounts and OAuth clients you are authorized to use, obtain consent, and check applicable terms and eligibility yourself. No account-safety or future-compatibility guarantee is made. The gateway does not bypass provider restrictions or create subscription entitlements.

## Routes

These are paths on the loopback listener, without a deployment-specific prefix. A TLS frontend may add its own prefix; configure clients with the complete versioned base URL.

| Method and path | Behavior |
| --- | --- |
| `GET /v1beta/models`, `GET /v1beta/models/<id>` | Discover the selected account's real `gemini-*` catalog; no pagination query |
| `POST /v1beta/models/<id>:generateContent` | Native Gemini request parts, tools, media, and signatures |
| `POST /v1beta/models/<id>:streamGenerateContent?alt=sse` | Gemini SSE with the upstream `response` envelope unwrapped |
| `POST /v1beta/models/<id>:countTokens` | Real upstream counting of contents only |
| `GET /v1/models`, `GET /v1/models/<id>` | OpenAI-shaped model discovery, when compatibility is enabled |
| `POST /v1/chat/completions` | Explicit Chat Completions conversion |
| `POST /v1/responses` | Stateless, full-history Responses conversion |
| `POST /v1/images/generations`, `POST /v1/images/edits` | Gemini-backed image generation/editing, returning inline base64 |
| `POST /v1/audio/transcriptions`, `POST /v1/audio/translations` | Gemini-backed file-audio transcription/English translation |
| `GET /v1beta/capabilities`, `GET /v1/capabilities` | Gateway implementation features and limitations, not an entitlement promise |
| `GET /quota` | Authenticated per-account quota information; keep private |
| `GET /healthz` | Unauthenticated process liveness only |
| `POST /v1internal:<method>` | Allowlisted native relay; keep local/private |

The `/v1/` API, including its capabilities route, requires `--openai-compat`. Adapted APIs require a credential source and a proxy client key. They accept `Authorization: Bearer <proxy-key>` or `X-Goog-Api-Key: <proxy-key>`; if both are present, they must match. `/quota` specifically expects the Bearer header. Do not put keys in URL query parameters: adapted generation/discovery routes reject unsupported queries, including `?key=`. Client proxy keys are not used as Google credentials.

Use model IDs returned by discovery. Do not invent OpenAI aliases such as `whisper` or `gpt-image`, or add a UI provider prefix to a model ID. Availability changes by account and over time; no example model name is an access guarantee.

## Runtime setup

### Secrets and state

Keep the following separate:

| Runtime file | Purpose |
| --- | --- |
| Client key | Authenticate callers to this proxy, not to Google |
| OAuth client configuration | JSON containing your authorized installed-app `client_id` and `client_secret` |
| Account credentials | OAuth token state written by `agy-proxy login`, one file per account |

Do not commit these files, embed them in Nix expressions, build them into an image, or put them in the Nix store. Use private regular files, normally mode `0600`; the account directory must be private, normally `0700`, owned by the process user. Account credential files must also be owned by that user and cannot be symlinks. Protected systemd credentials are supported for the client key and OAuth client configuration.

The runtime OAuth client configuration has this shape, with your own values supplied outside the repository:

```json
{"client_id":"<your-installed-app-client-id>","client_secret":"<your-installed-app-client-secret>"}
```

No real OAuth client identifiers or secrets are bundled. The account must already meet provider requirements and have an available project. If discovery cannot find a project, use the official client to complete setup; the gateway does not perform onboarding or change your subscription.

For a manual local setup, create private state and a random client key once:

```sh
umask 077
STATE="$HOME/.local/state/agy-proxy"
mkdir -p "$STATE/accounts"
chmod 700 "$STATE" "$STATE/accounts"
# First setup only; do not overwrite an existing key to restart the service.
openssl rand -hex 32 > "$STATE/client-key"
```

Securely provision `$STATE/oauth-client.json` separately, then log in and start:

```sh
agy-proxy login --credential-dir "$STATE/accounts" \
  --account example --oauth-client-file "$STATE/oauth-client.json"

agy-proxy --listen 127.0.0.1:8319 \
  --client-key-file "$STATE/client-key" \
  --credential-dir "$STATE/accounts" \
  --oauth-client-file "$STATE/oauth-client.json" \
  --refresh-credentials --openai-compat
```

`example` is an arbitrary local label, not an email address. Omit `--openai-compat` for Gemini-only adapted APIs. Omit `--refresh-credentials` if the token files belong to another application: independent refresh is only for files produced by this service's own login flow.

### Login

`agy-proxy login` requires `--credential-dir`, `--account`, and `--oauth-client-file`. It prints a Google consent URL, listens on a loopback OAuth callback, and has a ten-minute limit. Select your own intended account in the browser and check the email in the terminal confirmation. Email is shown interactively, not included in the stored token JSON. Treat terminal/session recordings accordingly.

Optional flags:

- `--callback-port PORT`: default `51121`; the browser callback is `http://localhost:PORT/oauth-callback`.
- `--force`: explicitly replace an existing credential file for that label. Without it, overwriting is refused.

On NixOS, use the module's `sudo agy-proxy-login --account example` helper. It runs login as the service user with the configured OAuth client credential, rather than creating root-owned account files.

For a remote NixOS server, keep an SSH tunnel open from the browser machine. Replace the uppercase placeholders with your own destination:

```sh
ssh -t -o ExitOnForwardFailure=yes \
  -L 51121:127.0.0.1:51121 ADMIN@SERVER \
  'sudo agy-proxy-login --account example'
```

Open the printed URL locally. If the local port is occupied, change both the forwarded port pair and `--callback-port`. Cancel the helper with `sudo systemctl stop agy-proxy-login`. The callback is not a public HTTP login endpoint; do not publish it through the API frontend. Never share OAuth URLs, callback URLs, authorization codes, token JSON, or refresh tokens in issues or chat.

### Server flags

| Flag | Default / meaning |
| --- | --- |
| `--listen` | `127.0.0.1:8319`; only loopback addresses are allowed |
| `--client-key-file` | Private runtime client key file; at least 16 non-whitespace characters, at most 4096 file bytes |
| `--credential-dir` | Private directory of account JSON files |
| `--refresh-credentials` | Off; refresh and atomically save this service's own files before expiry |
| `--oauth-client-file` | Runtime OAuth client JSON; required for independent refresh |
| `--keychain` | Off; read the native macOS consumer Keychain credential instead of a directory |
| `--refresh-with-agy` | Off; absolute `agy` executable path for optional Keychain refresh |
| `--openai-compat` | Off; enable the supported `/v1/` compatibility routes |
| `--upstream-header-timeout` | `120s`; range `1s`–`10m` |
| `--user-agent` | Observed Antigravity CLI protocol profile; explicit override if needed |
| `--max-body-bytes` | `67108864` (64 MiB); allowed range 1 byte–1 GiB; other hard caps still apply |

`--keychain` requires macOS and cannot be combined with `--credential-dir`. It reads service `gemini`, account `antigravity`, including the native `go-keyring-base64:` encoding. These are application lookup identifiers, not a person's account name. Keychain mode is single-account and read-only: it does not use or save refresh tokens. Near-expired credentials cause `503`; refresh with the official client. The optional `--refresh-with-agy` invokes `agy models` and rereads Keychain; it is disabled by default and is not a substitute for validating your client/version's refresh behavior.

### HTTP examples

For the manual setup above, this shell helper sends the key through curl's standard-input configuration rather than placing the expanded key in curl's argument list. Do not enable shell tracing or verbose HTTP tracing around secrets.

```sh
BASE=http://127.0.0.1:8319
agy_curl() {
  printf 'header = "Authorization: Bearer %s"\n' "$(cat "$STATE/client-key")" |
    curl --config - --fail-with-body "$@"
}

agy_curl "$BASE/v1beta/models"
# Set MODEL to an exact ID from discovery, without the leading "models/".
MODEL='<discovered-gemini-id>'
agy_curl -H 'Content-Type: application/json' \
  --data '{"contents":[{"role":"user","parts":[{"text":"Hello"}]}]}' \
  "$BASE/v1beta/models/$MODEL:generateContent"

# Requires --openai-compat; jq safely inserts the selected model ID.
agy_curl -H 'Content-Type: application/json' \
  --data "$(jq -n --arg model "$MODEL" \
    '{model:$model,messages:[{role:"user",content:"Hello"}],store:false}')" \
  "$BASE/v1/chat/completions"
```

Clients should disable automatic generation retries, especially for `429`, cancellations, and transport errors: a failed connection does not prove the upstream did no work. Use a stable session header for multi-turn tool histories.

## Gemini requests

Use REST camelCase fields. The gateway adds an outer `project`, `model`, `userAgent`, `requestType`, and `requestId` envelope. It only adds `sessionId` to the inner request when missing; it does not choose a thinking level, rewrite output limits or tool schemas, insert a native system prompt, or reconstruct tool history. JSON may be re-encoded: this is semantic rather than byte-for-byte passthrough.

- An explicit body `sessionId` is retained. Otherwise `X-Agy-Session-Id` supplies it; if absent, one is generated per request. Send a stable header and preserve complete returned model content and signatures for multi-turn calls.
- `X-Agy-Request-Id` can supply the request ID. Automatically generated IDs mimic the observed segmented format, not a real trajectory or an idempotency guarantee.
- Streaming unwraps only `response`; native outer `metadata` and `traceId` are not part of the Gemini response. Multiline data, comments, `event`, `id`, `retry`, and multiple candidates are supported. Truncated events/read failures terminate the connection, not a synthetic STOP/DONE. Client cancellation cancels upstream work.
- `countTokens` accepts native `contents`, optionally with a matching `model`, or a `generateContentRequest` wrapper containing only those fields. It rejects `systemInstruction`, tools, and other fields that this backend cannot reliably include. The response carries `X-Agy-Count-Scope: contents-only`. Do not interpret it as a total request-cost or subscription-billing estimate.

## Chat Completions

Conversion is explicit and does not claim OpenAI and Gemini semantics are identical.

- Leading system/developer messages become `systemInstruction` in order. Mid-conversation instructions are rejected rather than moved.
- Text, function tools, and `tool_choice` values `auto`, `none`, `required`, or a named function are supported. Parameter schemas are passed as `parametersJsonSchema`; enums, unions, constraints, and function names are not sanitized or renamed. Strict tool declarations are rejected.
- Tool results must match pending `tool_call_id` values. Adjacent results in a single tool round are grouped without reordering. Orphan, duplicate, missing, or interleaved results are rejected. Tool results support text and inline images; use native Gemini for audio/video tool results.
- Image/video input uses base64 data URLs; `input_audio` supports MP3/WAV. Remote media URLs are not fetched, avoiding arbitrary outbound requests on a caller's behalf.
- Supported controls include `temperature`, `top_p`, `seed`, `stop`, `n` (1–8), and `max_tokens`/`max_completion_tokens` (conflicting values are rejected). `reasoning_effort` accepts `minimal`, `low`, `medium`, `high`, and `xhigh`, mapped to native `thinkingLevel`; upstream model support still governs validity. Select the actual model ID for a model preset.
- `response_format` supports `text`, `json_object`, and non-strict `json_schema`. `strict:true`, `parallel_tool_calls:false`, legacy `functions`, logprobs, unsupported sampling fields, and `store:true` are rejected. Only `store:false` is accepted when supplied.

Responses are `chat.completion` JSON or SSE `chat.completion.chunk` events, preserving candidate indices. Visible thought text is exposed as `reasoning_content`. Completion usage includes candidate plus thought tokens, with reasoning/cached details when provided. STOP maps to `stop` or `tool_calls`, MAX_TOKENS to `length`, known safety endings to `content_filter`; unknown endings are not successful completion.

### Signature and tool-history replay

OpenAI's schema has no native carrier for Gemini thought signatures. The gateway therefore attaches `extra_content.agy` to assistant messages and tool calls:

```json
{"extra_content":{"agy":{"model":"<original-model-id>","parts":["<complete-native-model-parts>"]}}}
```

This is a schematic representation: actual `parts` are the returned native JSON objects. A function-call signature is also exposed as `extra_content.google.thought_signature` when present; absent signatures are not invented.

During streaming, text and tool arguments are emitted as they arrive. Complete replay metadata is emitted only at that candidate's native termination. A terminal tool entry contains its index and metadata, not repeated name/arguments/ID; do not append arguments a second time.

On the next turn, intact native parts take priority after validation against the model, visible assistant text, function names, and arguments. Part order, native call IDs, opaque fields, and signatures are preserved. Edited or cross-model histories are rejected. Tool history with neither intact replay metadata nor native signatures is rejected; the gateway does not invent bypass signatures or recover history from a global cache.

Clients must retain unknown fields and JSON number precision. Round-tripping complete SDK message objects may preserve them, but verify your SDK version; clients that rebuild messages using only `content` and `tool_calls` commonly lose the required metadata.

## Responses

The Responses adapter is stateless and supports a full-history text/multimodal/function-tool subset. There is no server-side response store or lookup.

- Request `include: ["reasoning.encrypted_content"]` when you need replay. Keep the complete returned `output` array, including the reasoning item, and append it unchanged to the original input history before adding the next user/tool result.
- Native parts and signatures are carried in the gateway's own AES-GCM `encrypted_content` format, using a purpose-derived key from the proxy key and a random nonce. This is not an OpenAI blob and does not decrypt hidden Google reasoning. Anyone holding the shared proxy key is in the same replay trust domain; it is not per-user isolation.
- Replay checks the model, preceding prompt context, visible output, function names, and arguments. Key rotation invalidates prior blobs. Switching Google accounts may invalidate native signatures; start a new conversation when needed.
- Generation controls include `max_output_tokens`, supported sampling settings, `reasoning.effort`, `reasoning.summary: "auto"`, function tools, and non-strict `text.format`. Summaries contain visible upstream thought text, not a promise of full internal reasoning. Unknown fields and duplicate JSON members are rejected.
- `store:true`, `previous_response_id` (even null), item references, hosted tools, background operation, automatic history truncation, WebSocket upgrades, and stored-response retrieval/deletion/cancellation are unsupported. When supplied, use `store:false`, `background:false`, and `truncation:"disabled"`.
- Streaming reports successful completion only after native termination. Failure or missing termination does not produce a synthetic `response.completed` or DONE. A genuine token-limit termination may be reported as incomplete.

## Images and audio

Image generation/editing requires a discovered `gemini-*` model whose ID contains `-image`, using the `image_gen` request lane.

- Generations accept JSON with `model` and `prompt`; only `n=1` and `response_format:"b64_json"` are supported.
- `size` accepts `1024x1024`, `2048x2048`, or `4096x4096`. A separate supported `aspect_ratio` is accepted; combining size with a non-square ratio is rejected.
- Edits accept multipart `image`/`image[]` plus prompt, at most four PNG/JPEG/WebP files. Unknown constraints such as masks are rejected, not ignored.
- Successful output contains `b64_json` and `mime_type`, optionally text as `revised_prompt`, not a hosted public URL. Missing images, blocked/truncated results, or invalid media cause an error; text alone is not substituted for an image.

File-audio endpoints require a discovered Gemini text model, not a Whisper alias or an image/TTS model. Supply multipart `file` with matching extension, Content-Type, and container signature for WAV, MP3, M4A/MP4, OGG, WebM, or FLAC. `language` is a two-letter lowercase language hint and `prompt` supplies vocabulary context. Results are either JSON `{ "text": "…" }` or plain text. Translation targets English. There are no timestamps, SRT/VTT, diarization, or streaming transcription guarantees. Unlike native text adaptation, these file-audio endpoints construct a transcription/translation instruction.

No `/videos`, `/audio/speech`, or realtime audio/video backend is provided.

## Limits and errors

- Default request and ordinary non-streaming response limit: 64 MiB. Multipart input is bounded in memory, not spooled to disk: 20 MiB per file and 32 MiB aggregate fields/files, with additional form/part limits. Image response decoding has its own caps.
- SSE events and accumulated replay are bounded (64 MiB event ceiling); compatibility response processing caps candidate count at 32, parts at 65,536, and tool calls at 128. Requested Chat `n` is more restrictive (1–8).
- The upstream response-header timeout defaults to 120 seconds, configurable between one second and ten minutes. Long image/audio/video-understanding requests may need that budget. A header timeout is a failure, not a retry signal or a total-stream time limit; frontend timeouts must also allow the intended workload.
- Generation POSTs are not automatically retried, and a single request is not replayed on another account. `429` reaches the caller. Future request routing may avoid the limited account; see [accounts](#accounts). This is not a mechanism for bypassing quotas or suspensions.
- Credential reads and initial project discovery failures generally yield local `503`. Invalid/conflicting keys yield `401`; invalid/unsupported fields yield `400`; size violations yield `413`.
- Upstream non-success statuses and Retry-After are preserved where applicable. Gemini generation errors relay upstream bodies; Chat and Responses may include upstream JSON in `error.details`. These bodies can contain echoed content or identifiers: do not publish them without review. Media endpoints intentionally withhold raw upstream diagnostics.
- Adapted generation transport errors return `502` with a diagnostic ID, failure class, phase, and elapsed time where available. The corresponding `httptrace` diagnostic log omits request bodies, URLs, authorization headers, and raw error strings. Not every local/discovery failure carries this diagnostic structure.
- Known unsupported storage/Files/cache/batch/embeddings/TTS/video/Responses-action routes return `501` when the relevant API family is enabled; unknown or disabled routes may return `404`.

## Accounts

Each `<label>.json` in `--credential-dir` represents one authorized Google account. Labels must match `[a-z0-9][a-z0-9-]{0,31}`. Directory contents are rescanned on each allocation, so adding/removing an account does not require restarting. A non-private or incorrectly owned directory provides no usable accounts and requests receive `503`.

- **Model eligibility:** with multiple accounts, each account's `fetchAvailableModels` catalog is cached for an hour; failed catalog discovery is retried after a minute. Known accounts without the model are skipped when alternatives exist; unknown catalogs remain candidates. If no eligible alternative is known, routing falls back rather than inventing availability. A single-account pool does not prefetch a routing catalog. Projects are discovered separately per account.
- **Session affinity:** Chat, Responses, and media accept `X-Session-Id` or `X-Agy-Session-Id` (conflicting values are rejected). Native Gemini generation uses body `sessionId` or `X-Agy-Session-Id`; token counting uses `X-Agy-Session-Id`. A new session hashes onto an account and an active binding normally remains for a 30-minute idle window, subject to a bounded in-memory session table. Bindings are not persisted across restarts. Keep sessions stable because signatures, replay, and implicit caching may be account-specific.
- **Rate-limit cooldown:** a model-specific `429` starts a cooldown using Retry-After, a parseable upstream reset duration, or five minutes by default, capped at eight days. New sessions avoid cooled-down accounts when possible. The triggering `429` is still returned; there is no in-request failover. Existing sessions stay through cooldowns of at most 30 minutes, but can move if the account no longer serves the model or its cooldown is longer. This can invalidate signatures. If all suitable accounts are cooling down, the fallback account is still tried.
- **No session:** requests rotate among accounts. In particular, a model list is the selected account's catalog, not the union of the pool.
- **Suspended/disabled accounts:** the proxy does not automatically retire accounts returning `403`/`TOS_VIOLATION`. Remove the affected credential file from the scanned directory and keep any retained backup private. Respect the provider's restriction and appeal process; adding accounts is not a suspension workaround. Errors can be identified in the [access log](#access-log).

Do not use email addresses or other personal identifiers as labels: account labels are included in logs and quota responses. Do not share subscription access unless provider terms permit it. Credential refresh is serialized and atomically saved, and does not intentionally overwrite a separately completed login.

## Quota

`GET /quota`, with `Authorization: Bearer <proxy-key>`, calls `retrieveUserQuotaSummary` for every current account. The response shape is:

```json
{"accounts":[{"account":"<local-label>","summary":{}}]}
```

`summary` contains the upstream JSON rather than the empty illustrative object above; an individual failure is represented by an `error` field instead. Quota calls are access-logged as `action=retrieveUserQuotaSummary`.

Upstream summaries can describe remaining fractions and reset timestamps by model group and window (for example weekly and five-hour windows). They are not token balances or an exact billing estimate, and their upstream schema can change. Do not infer supported generation models from quota-group names.

Keep this route private: it reveals pool labels and account quota metadata. Loopback binding and API-key checking are not a separate administrator role. The handler has no special source-address restriction; if a TLS frontend forwards `/quota`, anyone with the shared proxy key may query it. Restrict forwarding to intended API paths and poll conservatively if building your own metrics exporter. No external metrics service or alerting configuration is bundled.

## Access log

Account-backed generation, countTokens, proxied model discovery, and quota calls routed through the accounting wrapper write a line when the handler closes the upstream response. Transport failures also get a call record. Internal project/catalog discovery and the native relay do not all pass through that wrapper; this is not a complete billing ledger or a claim that every HTTP request is recorded.

A schematic record:

```text
<5>agy-proxy upstream_call id=r-… route=/v1/chat/completions client=127.0.0.1 session=1a2b3c4d account=<local-label> action=streamGenerateContent model=gemini-example status=200 prompt=1200 cached=1000 output=34 thoughts=56 request_bytes=… response_bytes=… ms=… ua="example-client"
```

- `client` is the peer address, or a valid `X-Real-IP` when the immediate peer is loopback. A frontend must overwrite that header instead of trusting caller-supplied values. Local callers can supply it too, so it is not a strong identity proof.
- `ua` is the caller's sanitized and length-bounded User-Agent. Client IP, User-Agent, account labels, model, timestamps, and token counts are operational metadata and may identify people or usage patterns. Apply log access and retention policies; redact these fields before publishing logs.
- `session` is the first four bytes of SHA-256 of the session ID, encoded as hex, not the original ID. It is a short correlation hint, not a collision-resistant or anonymizing identifier; predictable IDs may be guessed.
- Usage comes from the last `usageMetadata` found in the retained response tail. Missing usage is omitted. Error records include a recognized upstream `reason` or status name when available.
- Prompt/output bodies, proxy keys, and OAuth tokens are not intentionally written by this logger. Headers and arbitrary upstream text can still contain personal data elsewhere in your deployment; do not enable broad request/body logging at the frontend.
- Successful upstream HTTP calls use notice (`<5>`), failures warning (`<4>`). An HTTP `200` does not prove a stream later completed cleanly: the client must validate protocol termination.

With the NixOS service, inspect locally using:

```sh
journalctl -u agy-proxy --grep upstream_call
journalctl -u agy-proxy --grep upstream_transport_failure
```

## Native relay and protocol profile

For local protocol inspection, run a relay without an account source:

```sh
agy-proxy --listen 127.0.0.1:8319
# In another terminal, using your independently installed official CLI:
CLOUD_CODE_URL=http://127.0.0.1:8319 agy
```

The native relay allowlists POST methods under `/v1internal:`: `loadCodeAssist`, `fetchAvailableModels`, `fetchAdminControls`, `fetchUserInfo`, `listExperiments`, `retrieveUserQuotaSummary`, `writeTrajectoryAcls`, `generateContent`, `streamGenerateContent`, and `countTokens`. Only streaming generation accepts `?alt=sse`; arbitrary queries are rejected.

Native requests supply their own Google Bearer token; the relay does not inject credentials from the account pool. If a proxy key is configured, native callers additionally need `X-Agy-Proxy-Key`. It preserves body bytes, native User-Agent, Google authorization, and SSE data while rewriting transport headers and removing selected proxy/forwarding/idempotency headers. The production origin is fixed to `https://daily-cloudcode-pa.googleapis.com`, is not caller-selectable, and redirects are not followed. This is not a general-purpose HTTP proxy.

The default adapted User-Agent reflects the Antigravity CLI **1.5.22**, macOS arm64 consumer profile
observed against an offline mock on 2026-12-03. Adapted consumer calls **omit
`X-Goog-User-Project`**: the internal `cloudaicompanionProject` (for example `aicode-consumers`)
is not a caller-owned quota/billing project and remains in request bodies only. Caller-supplied
billing headers are not forwarded. The native relay preserves the native caller's project header
instead. Version 0.8.2 fixes the incorrect automatic header introduced in 0.8.1. The observation is
version/platform-specific, not a specification of all desktop or enterprise clients. See the
[evidence, reproduction tool, and release analysis](protocol-1.5.22.md), including the limits of
mock testing and why Developer API `max` support is not copied to the subscription adapter.
`CLOUD_CODE_URL` overrides the observed Cloud Code endpoint; the separate `AGY_LLM_GATEWAY_URL`
integration changes other client behavior and is not interchangeable.

An observed generation envelope has this shape:

```json
{
  "project": "<discovered-project>",
  "requestId": "agent/<uuid>/<unix-ms>/<uuid>/1",
  "model": "<discovered-gemini-id>",
  "userAgent": "antigravity",
  "requestType": "agent",
  "request": {
    "sessionId": "<session-id>",
    "contents": [],
    "tools": [],
    "generationConfig": {"thinkingConfig": {"includeThoughts": true, "thinkingLevel": "HIGH"}}
  }
}
```

Native labels are client trajectory metadata, not something this adapter fabricates. SSE envelopes can contain `response`, `metadata`, and `traceId`, with multiple candidates, signatures, and usage inside the response. Preserve candidate indices and real termination rather than treating a bare EOF as success. Matching a protocol profile is not an assurance that upstream policies permit a request.

## Tests

From the standalone repository root:

```sh
nix develop -c go -C pkgs/agy-proxy test -race ./...
nix develop -c go -C pkgs/agy-proxy vet ./...
```

Or with Go available:

```sh
cd pkgs/agy-proxy
go test -race ./...
go vet ./...
```

Default tests use synthetic credentials and local HTTP servers. They cover native body fidelity, authentication, fixed routes, credential/header handling, tool/signature/schema replay, multiple candidates and SSE framing, EOF/cancellation, no automatic generation replay, Responses encryption/tamper checks, media limits, and contents-only counting. They do not require live provider credentials.
The retained CLI 1.5.22 metadata fixture also pins the observed UA/build and envelope. Cross-route
regressions forbid inferred consumer quota headers and preserve suspension, billing action-link, ordinary
403, 401, and 429 errors without replay/failover. Optional official-CLI mock probing is documented
[separately](protocol-1.5.22.md); it is not a live entitlement or compatibility test.

The live Chat test is explicitly opt-in and consumes quota. Supply a trusted HTTPS Gemini base URL and a private proxy-key file only if you intend real generation calls:

```sh
AGY_CHAT_LIVE_URL=https://gateway.example/your-prefix/v1beta \
AGY_CHAT_LIVE_KEY_FILE="$STATE/client-key" \
  go -C pkgs/agy-proxy test -run '^TestChatLiveThroughGemini$' -v -timeout 3m .
```

The retained live fixture uses a specific model ID; check its availability before enabling it. Keep `AGY_CHAT_LIVE_URL` and `AGY_CHAT_LIVE_KEY_FILE` unset for offline tests. Use synthetic images/video/audio in manual media tests, never somebody else's private image, recording, or conversation without authorization.
