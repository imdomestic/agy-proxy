# agy-proxy

A small, standard-library-only Go gateway for the Antigravity subscription protocol. It provides a loopback native relay, a minimally adapting Gemini API, and opt-in OpenAI-compatible Chat Completions, stateless Responses, image, and file-audio endpoints.

This is an **independent hobby protocol integration**, not an official Google, Antigravity, or OpenAI product. It is not affiliated with or endorsed by those providers. Subscription access is not a general-purpose API entitlement. Using unofficial clients or sharing subscription access may violate provider terms and may lead to service restrictions or account suspension. You are responsible for consent, eligibility, applicable terms, and use of your own accounts. There is no guarantee of compatibility, availability, or account safety; this project does not bypass restrictions or provision access.

## Scope

- Real upstream generation, streaming, model discovery, and contents-only token counting.
- Explicit compatibility conversion, native tool/signature replay, and bounded inline media.
- Private runtime OAuth state, optional refresh, and session-aware account selection.
- No automatic generation retries, credit purchases, implicit onboarding, or arbitrary upstream URLs.
- No Files storage, explicit context cache API, embeddings, batch jobs, TTS, video generation, hosted tools, or Responses server-side storage.

See the [protocol and operations guide](docs/agy-proxy.md), particularly [accounts](docs/agy-proxy.md#accounts), [quota](docs/agy-proxy.md#quota), and [access-log privacy](docs/agy-proxy.md#access-log).

## Build and run

Requires Nix with flakes, or Go 1.26 or newer on a supported Unix platform.

```sh
nix build .#agy-proxy
nix run .#agy-proxy -- --help
```

Without Nix:

```sh
cd pkgs/agy-proxy
go build -o agy-proxy .
./agy-proxy --help
```

The program only binds loopback; the default is `127.0.0.1:8319`. Without a credential source it is a native relay, not an anonymously usable subscription API. For an authenticated local Gemini/OpenAI endpoint, follow [runtime setup](docs/agy-proxy.md#runtime-setup). OAuth client configuration is not bundled: supply your own authorized installed-app client at runtime. OpenAI compatibility is disabled unless `--openai-compat` is set.

Remote access needs an authenticated TLS frontend and suitable network access controls. Forward only the intended `/v1beta/` and, if enabled, `/v1/` routes. Do not expose the native control plane, OAuth callback, or `/quota` by forwarding the whole listener. `/healthz` is only a process-liveness check, not a credential or upstream readiness check.

## Nix flake interface

Per-system outputs are defined for `x86_64-linux`, `aarch64-linux`, `x86_64-darwin`, and `aarch64-darwin`.

| Output | Purpose |
| --- | --- |
| `packages.<system>.default` | Default `agy-proxy` executable package |
| `packages.<system>.agy-proxy` | Named executable package |
| `overlays.default` | Adds `pkgs.agy-proxy` |
| `nixosModules.default` | NixOS service module |
| `nixosModules.agy-proxy` | Named alias of the NixOS module |
| `devShells.<system>.default` | Go development environment |
| `checks.<system>.agy-proxy` | Offline package/test check |

The NixOS module is Linux-only; package and development outputs also cover macOS. Declared outputs do not imply every system has been built on the current machine.

### NixOS service

Add the standalone flake as an input and import its module. Following your existing `nixpkgs` avoids a second nixpkgs input; choose a compatible Go/NixOS package set.

```nix
# In your flake's inputs:
inputs.agy-proxy = {
  url = "github:imdomestic/agy-proxy";
  inputs.nixpkgs.follows = "nixpkgs";
};
```

```nix
# In a NixOS module that receives inputs:
{inputs, ...}: {
  imports = [inputs.agy-proxy.nixosModules.default];

  services.agy-proxy = {
    enable = true;
    port = 8319;
    openaiCompat = true; # Optional; defaults to false.
    refreshCredentials = true;
    upstreamHeaderTimeoutSeconds = 120;

    # Strings naming files provisioned by your runtime secret manager.
    # Never use Nix path literals, builtins.readFile, or store-built secrets.
    clientKeyFile = "/run/secrets/agy-proxy/client-key";
    oauthClientFile = "/run/secrets/agy-proxy/oauth-client.json";
  };
}
```

The module loads those files using systemd credentials and runs as a dedicated `agy-proxy` service user. OAuth state lives in the private `/var/lib/agy-proxy/accounts` directory, not the Nix store. It supplies the `agy-proxy-login` helper:

```sh
sudo agy-proxy-login --account example
journalctl -u agy-proxy --grep upstream_call
```

`example` is a label you choose, not an email address. Login prints a consent URL and uses a loopback callback; remote login requires an SSH port forward. See [login](docs/agy-proxy.md#login). The module does not configure a public reverse proxy, certificate, firewall exception, or OAuth client registration for you.

The module's default package works without an overlay. To make `pkgs.agy-proxy` available to other configuration, optionally add:

```nix
{inputs, ...}: {
  nixpkgs.overlays = [inputs.agy-proxy.overlays.default];
}
```

Consumers can then use `pkgs.agy-proxy`, including an explicit `services.agy-proxy.package` override when desired.

## Development

From the repository root:

```sh
nix develop -c go -C pkgs/agy-proxy test -race ./...
nix develop -c go -C pkgs/agy-proxy vet ./...
nix build .#checks.x86_64-linux.agy-proxy
```

Use the current platform's check attribute on other systems. With Go already installed:

```sh
cd pkgs/agy-proxy
go test -race ./...
go vet ./...
```

Default tests use synthetic fixtures and local test servers; they do not access live OAuth credentials or require provider access. A separately gated live test requires explicit environment variables, makes real generation calls, and consumes account quota. Leave those variables unset for offline testing; see [tests](docs/agy-proxy.md#tests).

The current observed consumer profile is CLI **1.5.22** (macOS arm64). The
[compatibility investigation](docs/protocol-1.5.22.md) records release sources, artifact hashes,
mock-only observations, and limitations. An optional Python 3/macOS `sandbox-exec` probe exercises
an explicitly supplied official CLI against synthetic local responses without real credentials:

```sh
python3 scripts/probe-cli.py --agy /path/to/official/antigravity
```

It does not prove live model availability, provider acceptance, or account safety.

## Source provenance

This repository starts from a clean source snapshot extracted from `nix-config` commit `b812918269676e40563081520ee075eb9000de46`. Earlier development history remains in the original repository and is not imported here. The Go sources and `default.nix` remain under `pkgs/agy-proxy/`; the standalone flake is at the repository root and the NixOS module is `nixos/agy-proxy.nix`. Deployment-specific documentation is intentionally not included.

## License

[MIT](LICENSE).
