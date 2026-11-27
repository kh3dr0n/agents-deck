# The phone

A phone's browser shows the deck: the network listener (`:7341`, TLS 1.3) serves the phone page
(`backend/internal/web/static/phone.*`) and the `/v1` API to paired phones.

## Pairing

1. `agentctl pair phone` (or Settings, Network, Pair a phone) makes a one-time code: 8 characters
   from letters and digits that can't be mistaken for each other, shown as `XXXX-XXXX`, valid for 2
   minutes. It prints a QR code of `https://<the Mac's first LAN address>:7341/#code=XXXX-XXXX`; phones
   often can't resolve `.local` names, so the link uses the address.
2. The page reads the code from the link (and drops it from the address bar), or you type it, and
   sends `POST /v1/pair/browser {"code"}`. The answer sets the cookie `adeck_browser=<name>:<token>`
   (`Secure`, `HttpOnly`, `SameSite=Strict`, one year).
3. The deck records a device of kind `browser` with the token's SHA-256, never the token. Pairing the
   same name again replaces the token, so the old cookie stops working.

Ten wrong codes in a row cancel every code waiting, so an 8-character code can't be guessed in its
2 minutes. Details: [protocol.md, Browsers on the network](protocol.md#devices-and-security).

## What the phone may do

A phone gets scope `act` by default: it sees the deck and answers, prompts, focuses and interrupts
agents. `agentctl devices scope phone view` makes it look-only; `admin` adds stopping and resuming.
Writes must come from the page itself (`Origin`). It never reaches `/admin/v1` or `/node/v1`.

## The certificate warning

The deck signs its own server certificate with its own CA (`ca.pem` in the data folder), so a
browser warns once. Accept it, or install `ca.pem` on the phone as a user CA: Chromium-based browsers
then trust it; Firefox needs its "use third-party CA certificates" setting. The certificate covers
the Mac's `.local` name and its LAN addresses, and is made again when they change.

## Away from home

Use a VPN to the same listener (Tailscale or WireGuard). Never open `:7341` to the internet.
