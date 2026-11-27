# Notes for coding agents

agents deck, phone edition: a fork of brushknight/agents-deck that shows coding agents (Claude Code,
Codex) running on a Mac in a web dashboard and in a phone's browser. No boards, no desktop apps.

## Layout

| path | what |
|---|---|
| `backend/` | `agentctl`, the Go daemon and CLI. Go standard library plus `rsc.io/qr`; keep it that way. |
| `backend/internal/server` | the `/v1` API on three listeners; device certificates, browser pairing and scopes (`devices.go`, `browser.go`) |
| `backend/internal/web/static` | the dashboard (`settings.*`) and the phone page (`phone.*`), plain ES modules, embedded |
| `backend/internal/admin` | the management API, `/admin/v1` (Settings and the CLI) |
| `backend/internal/service` | starting the service at login: `brew services`, launchd, systemd |
| `Formula/agents-deck.rb` | the Homebrew formula |
| `docs/` | `protocol.md` (the API and security), `phone.md`, `mcp.md`, `harnesses.md` (adding a harness) |

## Before you open a PR

- `make test` (go vet, go test, and every page script parses)
- Keep `docs/protocol.md` in step with the code: the admin package checks its management API table
  against the routes.

## Rules

- No secrets, host names, IP addresses, user names or personal paths in code, tests, fixtures or docs.
  Tests use `192.0.2.x` (documentation range) and made-up names.
- Nothing on the network without TLS 1.3; the web dashboard and `/admin/v1` stay on `127.0.0.1`.
- A phone is a device: a name, a scope, the audit log and revocation, whatever way it pairs.
- Write plainly in docs and UI text: say what something does, from the user's side.

## Adding a harness

Follow [docs/harnesses.md](docs/harnesses.md): a client package under `backend/internal/<name>`, a
watcher in `backend/internal/daemon`, and a case in `harnessOf` (`harness.go`).
