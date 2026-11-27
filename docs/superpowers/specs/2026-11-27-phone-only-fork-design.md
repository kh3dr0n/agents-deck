# Phone-only fork: design

## Why

This fork is for running agents deck from a Mac and watching it from a phone's browser. The ESP32
boards, Bluetooth, the desk panel and the desktop apps are out of scope, and upstream compatibility
is not a goal (decided: cut loose from upstream).

## Goals

- One Go program, `agentctl`: the service, the web dashboard on `127.0.0.1:7340`, the phone page on
  `:7341`, and the CLI.
- Install and run on a Mac with Homebrew: `brew tap kh3dr0n/agents-deck <repo URL>`, `brew install
  agents-deck`, `brew services start agents-deck`. `make install` as the no-Homebrew path. Linux optional.
- `agentctl pair phone` prints a QR code of `https://<LAN IP>:7341/#code=XXXX-XXXX`.
- A short README: what it is, install, pair a phone, credit and a pointer to upstream.

## Non-goals

- Boards (Deck Link over USB, Wi-Fi, Bluetooth), firmware, flashing, the desk panel, the menu bar and
  tray apps, Windows packaging, the in-app self-update.

## Approaches

1. **Cut loose (picked).** Delete the hardware packages from the service, CLI, Settings and docs.
   Focused code; upstream changes need porting by hand.
2. Keep in sync: delete folders and apps, switch the Go hardware code off. Easy merges, dead code.

## Design

- Delete `firmware/`, `clients/`, `proto/`, the board docs, and the Go packages `link`, `ble`, `serial`,
  `flash`, `firmware`, `update`, with their CLI commands, `/admin/v1` endpoints, Settings pages, and the
  release workflow that builds the apps.
- Keep: agents, harnesses, hats, pets, projects, accounts, usage limits, MCP, machines (multi-node),
  paired network devices (certificates) and browsers (cookie).
- QR: `rsc.io/qr` (pure Go) rendered with half-block characters in the terminal.
- Homebrew: `Formula/agents-deck.rb` in this repo, built from source with Go, depends on `tmux`, with a
  `service` block running `agentctl serve`. `agentctl install` (the LaunchAgent) stays for people
  without Homebrew.
