# agents deck, phone edition

**Watch and answer your Claude Code and Codex agents from your phone.**

A small service on your Mac keeps track of every coding agent you run: who's working, who needs you,
what each one is doing, its context and cost. You see them as a deck of tiles, one pixel critter per
agent, in a web dashboard on the Mac and on any phone on your Wi-Fi. Tap an agent to answer its
question or permission prompt, interrupt it, or bring its terminal to the front on the Mac.

This is a fork of [agents deck](https://github.com/brushknight/agents-deck) by
[Grigorii Merkushev (brushknight)](https://github.com/brushknight), cut down to a **phone-only setup**:
the service, the web dashboard, the CLI and a page for your phone's browser. The original's ESP32
boards, Bluetooth, desk panel and desktop apps are not here. If you want those, use the original.

<p align="center"><img src="docs/images/web-board-v4.png" alt="the deck in the browser: agents as pixel critters on tiles" width="100%"></p>

- [Install](#install) · [Pair your phone](#pair-your-phone) · [Use it](#use-it) · [The CLI](#the-cli)
- [How it works](#how-it-works) · [Security](#security) · [Develop](#develop) · [Credits](#credits)

## Install

On a Mac with [Homebrew](https://brew.sh):

```bash
brew tap kh3dr0n/agents-deck https://github.com/kh3dr0n/agents-deck
```

```bash
brew install agents-deck
```

```bash
brew services start agents-deck
```

That's it: the service runs now and every time you log in. It brings `tmux` along, which is where
agents started from the deck run. Check it with `agentctl status` and `agentctl doctor`.

Update with `brew upgrade agents-deck`, then `brew services restart agents-deck`. Your agents keep
running across restarts.

**Without Homebrew** (macOS or Linux, needs Go 1.24 or later and tmux):

```bash
git clone https://github.com/kh3dr0n/agents-deck && cd agents-deck && make install
```

`make install` puts `agentctl` in `~/.local/bin` and starts the service at login (a LaunchAgent on
macOS, a systemd user unit on Linux). `make uninstall` takes it out again; your data folder
(`~/.local/share/agents-terminal`) stays.

## Pair your phone

```bash
agentctl pair phone
```

It prints a QR code and a short code like `R7S2-H44U`, good for 2 minutes and one use:

1. Scan the QR code with the phone's camera. It opens `https://<your Mac's IP>:7341/` with the code
   in the link, and the phone pairs by itself. (Or open that address and type the code.)
2. The first time, the browser warns about the certificate: the deck makes its own. Accept it once.
   To get rid of the warning, install the deck's `~/.local/share/agents-terminal/ca.pem` on the phone
   as a user CA (Android: Settings, Security, Encryption & credentials, Install a certificate).
3. The phone stays paired for a year. `agentctl devices` lists it; `agentctl devices revoke phone`
   cuts it off at once.

You can also pair from the dashboard: Settings, Network, **Pair a phone** shows the same QR code.

The phone and the Mac must be on the same network. Give the Mac a fixed address in your router so
the bookmark keeps working.

## Use it

**On the phone:** the deck as tiles; **Needs you** with only the agents that are asking, working or
finished and unseen; tap a tile for its card: the question with one button per answer, *focus
terminal*, *interrupt*, and its numbers (context, tokens, cost, turns). The ⤢ button goes full
screen, and the page keeps the screen awake while it's open. On a phone that lives on the desk,
also turn on Android's Developer options, **Stay awake**.

**On the Mac:** `agentctl web` opens the dashboard (only on this computer, `127.0.0.1:7340`), with
Settings for start at login, notifications, the CPU guard, projects, accounts and MCP tokens.

**Where agents come from:** the deck finds agents already running in [Orca](https://github.com/stablyai/orca),
[herdr](https://herdr.dev), [cmux](https://cmux.com) and the Codex app or CLI; it starts its own with
`agentctl new` (each in a tmux session); and it watches Claude Code sessions you started by hand once
you add them (`agentctl live`, `agentctl add`). Adding another harness: [docs/harnesses.md](docs/harnesses.md).

## The CLI

```text
agentctl new [dir] [-t title] [-c claude|codex]   start an agent and attach to it
agentctl ls                                       list agents
agentctl attach <agent>                           show an agent in this terminal (ctrl-q detaches)
agentctl rm <agent>                               stop and forget an agent
agentctl live / agentctl add <session>            Claude sessions started by hand, put one on the deck
agentctl web                                      open the dashboard
agentctl pair <name>                              pair a phone (QR code)
agentctl devices [revoke|remove <name>]           paired phones
agentctl status / agentctl doctor                 is the service running, is this Mac ready
agentctl mcp token create <name>                  let an agent (Claude Code) run the deck's agents, see docs/mcp.md
agentctl help                                     everything else
```

## How it works

One Go program, `agentctl`, is the service and the CLI. The service:

- watches your agents (Claude Code hooks, the harnesses above, its own tmux sessions) and keeps their
  state: status, the question they ask, context, tokens and cost;
- serves the dashboard on `127.0.0.1:7340`, for this Mac only, behind a one-time login link;
- serves the phone page and the same API on `:7341` over TLS 1.3, to paired devices only;
- answers the CLI on a unix socket in the data folder.

The API is in [docs/protocol.md](docs/protocol.md), MCP in [docs/mcp.md](docs/mcp.md), how the phone
pairs in [docs/phone.md](docs/phone.md).

## Security

- Nothing listens on the network without TLS 1.3. The dashboard and the management API stay on
  `127.0.0.1`, never on the network.
- A phone pairs with a one-time code (8 characters, 2 minutes, 10 wrong guesses cancel every code
  waiting) and keeps a random token in a `Secure`, `HttpOnly`, `SameSite=Strict` cookie. Only the
  token's hash is stored. Every change it makes is in the audit log, and revoking it works at once.
- This is weaker than the original's per-device client certificates: someone who copies the cookie
  off the phone gets in until you revoke it. Keep it to your home network; for away from home use a
  VPN such as Tailscale, never an open port.
- Nothing leaves your computer.

## Develop

```bash
make test    # go vet, go test, and the page scripts parse
make demo    # a simulated deck: dashboard on 127.0.0.1:17340, phone page on :17341
make build   # build/agentctl
```

The Go code is in `backend/` (standard library plus `rsc.io/qr`), the web pages are plain ES modules
in `backend/internal/web/static/`, embedded into the binary. Notes for coding agents are in
[AGENTS.md](AGENTS.md).

## Credits

agents deck is by **Grigorii Merkushev** ([brushknight](https://github.com/brushknight)): the
service, the deck, the critters and nearly everything else here are his work. If you like it, star
and support the original, [brushknight/agents-deck](https://github.com/brushknight/agents-deck), and
send improvements that aren't phone-only there first.

The per-project pixel hats were inspired by [“9 NEW Claude Mods that can truly change how you work”](https://www.youtube.com/watch?v=lDrAZ1wAyVs)
by Jay E ([RoboNuggets](https://www.youtube.com/@RoboNuggets)).
