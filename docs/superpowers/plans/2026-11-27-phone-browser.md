# Phone in the Browser Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A phone browser pairs with a one-time code and shows the board view on `:7341`.

**Architecture:** A new device kind `browser` in `devices.Registry` holds a token hash. `DeviceHandler`
accepts that token from a cookie when no client certificate is given, serves a few static files to
anyone, and keeps every other rule. A new static page draws the deck with `deck-core.js`.

**Tech Stack:** Go standard library; plain ES modules and CSS (no build step).

**Spec:** `docs/superpowers/specs/2026-11-27-phone-browser-design.md`

## Global Constraints

- Go: standard library plus `google.golang.org/protobuf` only.
- TLS 1.3 on `:7341` unchanged; `/admin/v1` never on the network listener.
- Cookie `adeck_browser=<name>:<token>`, `Secure`, `HttpOnly`, `SameSite=Strict`, `Path=/`, one year.
- Only the token's SHA-256 is stored. Default scope `act`.
- No host names, IPs or user names in code/tests; tests use `192.0.2.x`.

## Review Focus

- A revoked browser device's cookie must answer `401` at once.
- A cookie for a name that is now a `network`/`serial` device must not authenticate.
- A cross-origin `POST` with a valid cookie must answer `403`.
- A browser device must never reach `/v1/link`, `/v1/firmware/`, `/node/v1/`.
- Static files on `:7341` must be limited to the phone page's allowlist (no `settings.html`).

---

### Task 1: Browser devices in the registry

**Files:** Modify `backend/internal/devices/devices.go`; Test `backend/internal/devices/devices_test.go`

**Interfaces — Produces:**
- `const Browser = "browser"`; `Device.TokenHash string \`json:"tokenHash,omitempty"\``
- `func (r *Registry) AddBrowser(name string, scope Scope, tokenHash string) error` (refuses a name of another kind)
- `func (r *Registry) ByToken(tokenHash string) (Device, bool)` (kind browser, active, constant-time compare)

- [ ] Test `TestBrowserDevice`: AddBrowser then ByToken ok; wrong hash not ok; Revoke → not ok; AddBrowser over a network device errors; pairing again replaces the hash.
- [ ] Implement, `go test ./internal/devices`, commit.

### Task 2: Cookie auth and pairing on the network listener

**Files:** Create `backend/internal/server/browser.go`; Modify `backend/internal/server/devices.go` (DeviceHandler); Test `backend/internal/server/browser_test.go`

**Interfaces — Consumes:** Task 1. **Produces:** `POST /v1/pair/browser {"code"}` → `200 {"name","scope"}` + cookie; `func (s *Server) browserOf(r *http.Request) (devices.Device, bool)`.

- [ ] Tests over `tlsServer`: pairing with a good code sets the cookie and `GET /v1/state` with it answers 200; reused/wrong code 401; no cookie 401; revoked 401; `POST` answer with wrong Origin 403 and right Origin passes the scope check; `/v1/link` and `/node/v1/x` with cookie refused; `GET /` serves `phone.html`; `GET /settings.html` 404.
- [ ] Implement, `go vet ./... && go test ./internal/server`, commit.

### Task 3: The phone page

**Files:** Create `backend/internal/web/static/phone.html`, `phone.js`, `phone.css`

- [ ] Pair form → `POST /v1/pair/browser`; then `EventSource('/v1/events')`; deck tiles by `slot`; "Needs you" by `attentionSlot`; card with answer buttons, focus, interrupt, numbers; Wake Lock.
- [ ] Check in a desktop browser at phone width against `agentctl serve --demo`; commit.

### Task 4: CLI and docs

**Files:** Modify `backend/cmd/agentctl/main.go` (pair prints the page address); `docs/phone.md`, `docs/protocol.md`, `README.md` fork note.

- [ ] `go test ./...`, commit, push to the fork.
