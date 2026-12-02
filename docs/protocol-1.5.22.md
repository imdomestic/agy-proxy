# 2026-12-03: CLI 1.5.22 compatibility observation

## Evidence and limits

The [official latest release](https://github.com/google-antigravity/antigravity-cli/releases/tag/1.5.22)
was **1.5.22**, published 2026-12-02 07:05:10 UTC. The previously installed local CLI was 1.5.20;
the gateway still used a 1.5.9 User-Agent profile. The official repository publishes binaries,
release notes, and examples, not the implementation source of the consumer codec.

This investigation used the official macOS arm64 executable, **synthetic credentials**, a temporary
HOME/workspace, and a local mock. `sandbox-exec` denied outbound connections except to the mock's
loopback port, access to the real HOME, and Keychain security services. It did not read real tokens,
refresh or log in an account, contact the production gateway, or send a real generation request.
Blocked background user-info/telemetry calls are not successful provider observations.

The optional [`scripts/probe-cli.py`](../scripts/probe-cli.py) reproduces the observation. It requires
an explicitly supplied, trusted macOS CLI binary and refuses an unsandboxed fallback. It copies the
executable into a temporary directory so a binary installed under the real HOME does not require
opening that HOME to the sandbox. Only protocol metadata is printed: no authorization value,
native system prompt, tool schema, or conversation content is retained.

```sh
# Download/extract the official release yourself; do not replace your installed CLI.
gh release download 1.5.22 --repo google-antigravity/antigravity-cli \
  --pattern agy_cli_mac_arm64.tar.gz --dir /tmp/agy-1.5.22
# Extract to that directory, then:
python3 scripts/probe-cli.py --agy /tmp/agy-1.5.22/antigravity

# Optional comparison against an older executable without the usage subcommand:
python3 scripts/probe-cli.py --agy /path/to/agy-1.5.20 --usage-via-prompt
```

Hashes of the observed 1.5.22 artifacts (provenance, not a signature verification):

| Artifact | SHA-256 |
| --- | --- |
| `agy_cli_mac_arm64.tar.gz` | `41c133a87705e7ac33c5cb79f180c57ab1749468874fc11d1517f4e2b5f7e3ef` |
| extracted `antigravity` | `3c7890dbe3ecd9311ff89a0b68d82acc3438d4cdd1990e5c178b412e5ed0f90d` |

The retained [observation fixture](../pkgs/agy-proxy/testdata/cli-1.5.22.json) is intentionally a mock
transcript summary, **not a captured real account response**. A mock catalog can test request
serialization and response decoding, not entitlement, actual model availability, or upstream
acceptance of a particular thinking level.

## Wire behavior

Observed consumer User-Agent:

```text
antigravity/cli/1.5.22 (aidev_client; os_type=darwin; arch=arm64; cl=1034017464; auth_method=consumer)
```

- JSON POSTs use `Authorization: Bearer …`, `Content-Type: application/json`, and
  **`X-Goog-User-Project` equal to the known account project**. The header was also present in
  the 1.5.20 comparison; this is a gateway omission being fixed, not proof it was introduced in 1.5.22.
- Generation still uses `/v1internal:streamGenerateContent?alt=sse` and outer `project`, `model`,
  `requestId`, `userAgent: "antigravity"`, `requestType: "agent"`, and `request`.
- The request ID remains `agent/<uuid>/<unix-ms>/<uuid>/<sequence>`; inner `sessionId` is a
  negative decimal string in this observation. These are correlation metadata, not idempotency keys.
- Inner `contents`, `systemInstruction`, `tools`, `labels`, and `generationConfig` remain present.
  The mock's `thinkingLevel: 3` and `maxOutputTokens: 65536` produce `includeThoughts: true`,
  `thinkingLevel: "HIGH"`, and that output limit. **This does not establish universal CLI defaults.**
- The CLI accepts a native SSE `response` envelope and completes the synthetic turn. The gateway's
  existing unwrap/signature/termination logic needs no wire-format change for this observation.
- `agy usage --json` calls the existing `retrieveUserQuotaSummary` RPC with `{"project":"…"}`;
  it is not a new upstream `/usage` route. The mock's `groups[].buckets[]` summary is decoded into
  CLI command output successfully. The gateway continues returning quota JSON without interpreting
  it as a token balance or access entitlement.
- With a saved project, `loadCodeAssist` sends `cloudaicompanionProject` plus
  `metadata.ideType: "ANTIGRAVITY"`. The gateway's project-less bootstrap still has no project to
  put in that body/header; it does not invent one or perform onboarding.
- Existing native relay methods cover all methods observed here. Mutating methods, including
  purchasing credits or claiming quota resets, were not added to the allowlist.

For the recorded fields, the 1.5.20 and 1.5.22 mock runs differed only in User-Agent/build metadata.
This is not a claim that every byte or every CLI feature is unchanged.

## Release changes that should not be mistaken for consumer protocol changes

Sources: official [1.5.10](https://github.com/google-antigravity/antigravity-cli/releases/tag/1.5.10),
[1.5.14](https://github.com/google-antigravity/antigravity-cli/releases/tag/1.5.14),
[1.5.17](https://github.com/google-antigravity/antigravity-cli/releases/tag/1.5.17),
[1.5.20](https://github.com/google-antigravity/antigravity-cli/releases/tag/1.5.20),
[1.5.21](https://github.com/google-antigravity/antigravity-cli/releases/tag/1.5.21),
[1.5.22](https://github.com/google-antigravity/antigravity-cli/releases/tag/1.5.22), and the
[fixed changelog snapshot](https://github.com/google-antigravity/antigravity-cli/blob/6411ea2715d4eeda5fe47a8624e28eb8434c7d20/CHANGELOG.md).

| Official change | Gateway consequence |
| --- | --- |
| 1.5.22 distinguishes live account-suspension 403s from non-ban action-link/billing 403s in Remote Control | Do not treat every 403 or URL as a suspension, cooldown, or reason to fail over. Preserve status and details. |
| 1.5.20 accepts `xhigh`/`max` for custom models and maps `max` in the **Gemini Developer API** codec | Does not prove the subscription API accepts `thinkingLevel: "MAX"`. No speculative `max` mapping was added; native Gemini fields remain caller-owned. |
| 1.5.21 fixes finish reasons for empty safety-blocked responses and usage accumulation in the **direct Developer API** codec | Existing gateway tests already cover content-less safety endings and latest usage snapshots. Do not add automatic continuations or sum cumulative frames. |
| CLI retries some transient failures/pre-stream 401s; quota/spend/prepaid errors can be terminal | Agent-level recovery is not a gateway contract. The gateway still never replays generation, including 401/403/429. |
| CLI quota polling, credits warnings, countdown display, and `usage` output improve | Not evidence for a new quota RPC/schema, new model entitlement, or a need for more aggressive gateway polling. |
| New Developer API/enterprise models, orchestration, and multi-edit tools | Do not hardcode those as consumer catalog entries or copy CLI tool definitions into the gateway. |

## Changes and verification

Gateway 0.8.1 updates the **whole observed UA/build profile**, not just its version substring, and
adds the trusted project header to account-backed generation, discovery, quota, and media requests.
Token counting supplies the header only when its credential already knows a project; it does not
introduce a new project-discovery prerequisite. The native relay continues preserving the caller's
upstream authentication, UA, and project header unchanged.

Regression tests pin the captured profile, cover every adapted route's project header and caller
header isolation, and check suspension/action-link/plain 403, 401, and 429 responses across Gemini,
Chat, and Responses. Each client request causes exactly one generation call. A 403 neither creates
a cooldown nor silently switches the next bound request to another account. Raw Gemini errors and
OpenAI `error.details` retain provider information.

No live-account or fleet deployment acceptance is claimed. Matching serialization or changing a UA
**does not restore a suspended account, grant access, or make unofficial use permitted or safe**.
Respect provider restrictions and appeal decisions; do not use account rotation as a workaround.
