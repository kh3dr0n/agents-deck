# Phone in the browser: design

## Why

An old phone on the desk (a Pixel 5) should show the deck the way an ESP32 board does, from a plain
browser on the home Wi-Fi, without waiting for the planned phone app (`docs/phone.md`).

## Goals

- Open `https://<mac>.local:7341/` on the phone and see the board view: the tiles with their
  critters, the "Needs you" grid, and an agent's card where you answer its prompt.
- Pair it once with a one-time code from `agentctl pair <name>`, typed into the page.
- The phone is a real device: listed in `agentctl devices`, revocable, scoped, audited.

## Non-goals

- Settings, the management API (`/admin/v1`), starting agents: those stay on the Mac.
- Reaching the deck from outside the home network.
- Sending upstream: this breaks upstream's rule that every network client holds a device
  certificate, so it stays in this fork.

## Approaches

1. **Client certificate in the browser.** `agentctl pair` writes a `.p12`; you install it on Android
   and Chrome presents it. Keeps upstream's security model, but the setup on the phone is fiddly and
   Go's standard library can't write PKCS#12.
2. **Pairing code + cookie (picked).** The page takes the existing one-time code and gets a long
   random token in a cookie. Easiest on the phone; any browser works. Picked by the user as the
   easier way, knowing it adds a second way to authenticate on the network.
3. SSH tunnel to `127.0.0.1:7340`: no code change, already possible, but needs Termux and a running
   tunnel.

## Design

**Pairing.** `agentctl pair phone` is unchanged and prints the same 20-character code (2 minutes,
single use); it now also prints the page's address. The page `POST`s `/v1/pair/browser {"code"}` with
no client certificate. The server redeems the code, makes a 32-byte random token, records a device of
the new kind `browser` with the token's SHA-256 (never the token), and sets the cookie
`adeck_browser=<name>:<token>`: `Secure`, `HttpOnly`, `SameSite=Strict`, `Path=/`, one year. Pairing
the same name again replaces the token. Failed codes sleep 300 ms, as `/v1/pair` does.

**Requests.** On `:7341`, a request with no client certificate but a cookie whose token hashes to an
active `browser` device is that device: the same scope check (`NeedScope`), audit log and `Seen` as a
certificate. Writes must carry `Origin: https://<Host>`. A `browser` device may use `/v1/` only: never
`/v1/link`, `/v1/firmware/`, `/node/v1/`. Default scope `act`, like a board. Revoking it (`agentctl
devices revoke`) fails its next request.

**Static page.** `GET /`, `/phone.*`, `deck-core.js`, `pets.js`, `pet-poses.js` and the fonts are
served on `:7341` to anyone (they hold no data); everything else on the listener is unchanged. TLS
stays 1.3 with the deck's own server certificate, so the phone shows a certificate warning once
(or you install `ca.pem` as a user CA).

**The page** (`phone.html`, `phone.js`, `phone.css`): a pairing form when not paired; once paired,
`/v1/events` (SSE, cookie) drives:
- a top bar like the boards': `agents · 3 wait · 4 run`;
- the deck: tiles in board order (`slot`), drawn with `deck-core.js` (`spriteSVG`, `tileMeta`, hats,
  the context ring, colours as on the boards);
- "Needs you": the 16-spot grid by `attentionSlot`, as `settings.js` does; swipe or tap to switch;
- the card on tap: name, status line, the prompt with one button per option (`POST answer`), focus
  terminal, interrupt, and the numbers (context, tokens, cost, turns).
Portrait phone layout (2 or 3 columns), dark, full screen, a Screen Wake Lock while open.

## Left to the builder

Exact CSS, column count by width, how swipes switch pages, test names.
