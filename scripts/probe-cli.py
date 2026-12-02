#!/usr/bin/env python3
"""Observe an explicitly supplied official macOS CLI against an offline mock.

No real credentials, Google requests, native prompts, or tool schemas are saved.
This is an opt-in research tool, not a live protocol/entitlement test.
"""
import argparse
import hashlib
import http.server
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import sys
import tempfile
import threading

MODEL = "gemini-3.8-flash-tiered"  # A mock catalog entry, not an availability claim.
PROJECT = "offline-project"
TOKEN = "offline-synthetic-token"
REQUEST_ID = r"agent/[0-9a-f-]{36}/[0-9]+/[0-9a-f-]{36}/[0-9]+"


def probe(binary, usage_via_prompt=False):
    observed = {}
    lock = threading.Lock()

    class Handler(http.server.BaseHTTPRequestHandler):
        def log_message(self, *args):
            pass

        def do_POST(self):
            if self.headers.get("Transfer-Encoding") == "chunked":
                chunks = []
                while True:
                    size = int(self.rfile.readline().strip(), 16)
                    if not size:
                        self.rfile.readline()
                        break
                    chunks.append(self.rfile.read(size))
                    self.rfile.read(2)
                data = b"".join(chunks)
            else:
                data = self.rfile.read(int(self.headers.get("Content-Length", 0)))
            body = json.loads(data)
            item = {
                "user_agent": self.headers.get("User-Agent"),
                "quota_project": self.headers.get("X-Goog-User-Project"),
                "synthetic_bearer": self.headers.get("Authorization") == "Bearer " + TOKEN,
                "body_keys": sorted(body),
            }
            if "streamGenerateContent" in self.path:
                inner = body["request"]
                item.update(
                    envelope={k: body[k] for k in ("project", "model", "userAgent", "requestType")},
                    request_id_matches=bool(re.fullmatch(REQUEST_ID, body["requestId"])),
                    request_keys=sorted(inner),
                    session_id_is_negative_decimal=bool(re.fullmatch(r"-[0-9]+", inner["sessionId"])),
                    generation_config=inner.get("generationConfig"),
                )
            elif "loadCodeAssist" in self.path:
                item["body"] = body
            with lock:
                observed[self.path] = item
            if self.path == "/v1internal:loadCodeAssist":
                reply = {"cloudaicompanionProject": PROJECT, "currentTier": {"id": "g1-pro-tier"}}
            elif self.path == "/v1internal:fetchAvailableModels":
                reply = {
                    "models": {MODEL: {
                        "displayName": "Offline Flash", "model": "MODEL_PLACEHOLDER_M18",
                        "apiProvider": "API_PROVIDER_GOOGLE_GEMINI", "supportsThinking": True,
                        "thinkingLevel": 3, "maxTokens": 1048576, "maxOutputTokens": 65536,
                    }},
                    "defaultAgentModelId": MODEL,
                    "agentModelSorts": [{"displayName": "Offline", "groups": [
                        {"displayName": "Offline", "modelIds": [MODEL]},
                    ]}],
                }
            elif self.path == "/v1internal:retrieveUserQuotaSummary":
                reply = {"groups": [{"displayName": "Offline Gemini", "buckets": [{
                    "bucketId": "offline-weekly", "window": "weekly", "remainingFraction": 0.75,
                    "resetTime": "2099-01-01T00:00:00Z",
                }]}]}
            elif self.path == "/v1internal:streamGenerateContent?alt=sse":
                self.send_response(200)
                self.send_header("Content-Type", "text/event-stream")
                self.end_headers()
                reply = {"response": {"candidates": [{"index": 0, "content": {
                    "role": "model", "parts": [{"text": "offline-ok"}],
                }, "finishReason": "STOP"}]}}
                self.wfile.write(("data: " + json.dumps(reply) + "\n\n").encode())
                return
            else:
                reply = {}
            try:
                self.send_response(200)
                self.send_header("Content-Type", "application/json")
                self.end_headers()
                self.wfile.write(json.dumps(reply).encode())
            except (BrokenPipeError, ConnectionResetError):
                pass  # The CLI may cancel background discovery when its command ends.

    with tempfile.TemporaryDirectory(prefix="agy-offline-") as directory:
        root = Path(directory)
        home = root / "home"
        state = home / ".gemini/antigravity-cli"
        state.mkdir(parents=True, mode=0o700)
        token = state / "antigravity-oauth-token"
        token.write_text(json.dumps({"token": {
            "access_token": TOKEN, "token_type": "Bearer", "expiry": "2099-01-01T00:00:00Z",
        }, "auth_method": "consumer", "project_id": PROJECT}))
        token.chmod(0o600)
        # A binary installed below the real HOME must not grant access to that HOME.
        executable = root / "agy"
        shutil.copy2(binary, executable)
        digest = hashlib.sha256()
        with executable.open("rb") as stream:
            for block in iter(lambda: stream.read(1 << 20), b""):
                digest.update(block)
        server = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Handler)
        sandbox = root / "offline.sb"
        sandbox.write_text("\n".join([
            "(version 1)", "(allow default)", "(deny network-outbound)",
            f'(allow network-outbound (remote ip "localhost:{server.server_port}"))',
            f"(deny file-read* file-write* (subpath {json.dumps(str(Path.home()))}))",
            '(deny mach-lookup (global-name "com.apple.securityd")',
            ' (global-name "com.apple.securityd.xpc") (global-name "com.apple.secd"))',
        ]))
        env = {
            "HOME": str(home), "PATH": "/usr/bin:/bin", "TMPDIR": str(root),
            "XDG_CONFIG_HOME": str(home / ".config"), "TERM": "dumb", "NO_COLOR": "1",
            "CLOUD_CODE_URL": f"http://127.0.0.1:{server.server_port}",
        }
        command = ["/usr/bin/sandbox-exec", "-f", str(sandbox), str(executable)]

        def run(*args):
            result = subprocess.run(command + list(args), cwd=home, env=env,
                                    capture_output=True, text=True, timeout=40)
            if result.returncode:
                raise RuntimeError(f"offline CLI {args!r} failed: {result.stderr.strip()}")
            return result.stdout.strip()

        threading.Thread(target=server.serve_forever, daemon=True).start()
        try:
            version = run("--version")
            generation = json.loads(run("--model", MODEL, "--print-timeout", "15s",
                                        "--output-format", "json", "-p",
                                        "Say offline-ok. Do not use tools."))
            usage_command = ["-p", "/usage", "--output-format", "json"] if usage_via_prompt else ["usage", "--json"]
            usage = json.loads(run(*usage_command))
            if generation.get("response", "").strip() != "offline-ok" or usage.get("status") != "SUCCESS":
                raise RuntimeError("offline mock did not complete both commands")
            with lock:
                requests = dict(observed)
            return {"cli_version": version, "binary_sha256": digest.hexdigest(),
                    "mock_only": True, "generation_succeeded": True, "usage_succeeded": True,
                    "usage_command": usage_command, "requests": requests}
        finally:
            server.shutdown()
            server.server_close()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--agy", type=Path, required=True, help="trusted official macOS CLI binary")
    parser.add_argument("--usage-via-prompt", action="store_true",
                        help="probe older CLIs with -p /usage instead of the 1.5.22 usage subcommand")
    args = parser.parse_args()
    if sys.platform != "darwin" or not Path("/usr/bin/sandbox-exec").is_file():
        parser.error("requires macOS sandbox-exec; refusing an unsandboxed fallback")
    if not args.agy.is_file() or not os.access(args.agy, os.X_OK):
        parser.error("--agy must name an executable file")
    print(json.dumps(probe(args.agy.resolve(), args.usage_via_prompt), indent=2, sort_keys=True))


if __name__ == "__main__":
    main()
