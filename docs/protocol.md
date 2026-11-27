# agents deck protocol v1

One Go daemon (`agentctl serve`) owns all agent state. Clients:

| client | transport | auth |
|---|---|---|
| an app or panel with its own key | HTTPS on the network, `:7341`, **TLS 1.3 only** | a **client certificate per device**, signed by the deck's CA; scope view, act or admin |
| a phone's browser (this fork) | HTTPS on the network, `:7341`, TLS 1.3 | a token in a Secure, HttpOnly, SameSite=Strict cookie, from the one-time code of `agentctl pair` ([below](#browsers-on-the-network-this-fork)); scope view, act or admin |
| web UI (served by the daemon) | HTTP on `127.0.0.1:7340` only | HttpOnly SameSite=Strict cookie set by a one-time login URL from `agentctl web` |
| Claude Code hooks, `agentctl` CLI | unix socket `~/.local/share/agents-terminal/agentd.sock` (0600); on Windows `%LOCALAPPDATA%\agents-deck\agentd.sock` (Windows 10 1803 and later have unix sockets) | filesystem permissions: your user (on Windows, the folder under your profile is private to you) |
| MCP clients (an orchestrating agent such as Claude Code), [mcp.md](mcp.md) | `POST /mcp` on `127.0.0.1:7340` (Streamable HTTP), or `agentctl mcp` (stdio) through the unix socket (`POST /local/mcp`) | an **MCP token** (`Authorization: Bearer adk_…`) on both: made in Settings, MCP, kept only as a SHA-256 hash; scope view, act or admin |

Every listener serves the same `/v1` API. Nothing listens on the network without TLS and a device certificate.
The MCP endpoint is served only on the loopback dashboard (`POST /mcp`) and the unix socket (`POST
/local/mcp`), never on the network, and needs an MCP token on both: each tool call runs the `/v1` API
through the same scope check and audit log as a paired device, as `mcp:<token name>` ([mcp.md](mcp.md)).
The management API (`/admin/v1`, [below](#management-api-adminv1)) is served only on the unix socket and the
loopback dashboard, never on the network.
The loopback listener rejects any `Host` other than `127.0.0.1:7340`/`localhost:7340` and any
mutating request whose `Origin` is not that host.

## Endpoints

| method | path | body | result |
|---|---|---|---|
| GET | `/v1/state` | – | `State` |
| GET | `/v1/events` | – | Server-Sent Events, see below |
| POST | `/v1/agents/{id}/answer` | `{"promptId": "...", "key": "1"}` | `204`; `409` if `promptId` is no longer the agent's current prompt; `400` if `key` is not one of its options |
| POST | `/v1/agents/{id}/prompt` | `{"text": "fix the failing test", "mode": "now"}`; `mode` `now` (default), `interrupt`, `queue` or `type`; with `queue`, `"position": "back"` (default) or `"front"` | `204`: types the text into the agent's session and presses Enter, as if you typed it there. Text: 1 to 4000 bytes of UTF-8, newlines and tabs but no other control characters; it goes in as one paste (bracketed, when the program asks for that), so its newlines don't submit it early. Works for agents the deck started (tmux) and agents in herdr, cmux or Orca. `now`: `409` while the agent works on a turn, waits on a question (answer it instead), is still starting or has exited. `interrupt` (or the older `"interrupt": true`): a working or asking agent gets Esc first. `queue`: `200` `{"status": "sent"}` when the agent is idle and nothing is queued for it (typed in at once), else `202` `{"status": "queued", "id": "q3k9x2a", "position": 2}`: kept, and typed in once the agent's turn ends (status `idle`), one queued prompt per turn, next first; `front` puts it before the prompts queued earlier. An agent waiting on a question or permission holds its queue: nothing is answered for you, and the queue goes on after the turn your answer finishes. While the computer is busy, the CPU guard holds every queue (`cpu` in `GET /admin/v1/system`); a prompt to an idle agent with nothing queued still goes in at once, unless it comes from an MCP client (`mcp:<token>`): that one waits in the queue too. At most 20 queued per agent (`409` beyond); kept across restarts (`prompt-queue.json`); `409` for an agent that has exited. `type`: `204`, typed in now even while the agent works, so the tool's own queue holds it, as when you type ahead in its chat (Claude Code reads it at its next step, during the current turn); the deck's queue doesn't list it. `409` while the agent waits on a question (the text would answer it), is starting or has exited. Agents the deck can't see the status of (Codex, Gemini or a shell started here) take it at any time, in every mode. `422` for a session started by hand in another terminal or in the Codex app: nothing can type into another app's terminal. `404` unknown agent |
| GET | `/v1/agents/{id}/queue` | – | `200` `{"queue": [{"id", "text", "by", "queuedAt"}]}`: the prompts queued for the agent, next first; `by` is who queued it (`mcp:<token>`, a device's name, `web` or `local`). `404` unknown agent |
| POST | `/v1/agents/{id}/queue/{qid}/cancel` | – | `204`: takes a queued prompt back before it is typed in. `404` when it was sent or cancelled already |
| POST | `/v1/agents/{id}/focus` | – | `204` — brings the agent's terminal to the front on the Mac (iTerm tab / overlay) |
| POST | `/v1/agents/{id}/interrupt` | – | `204` — sends Esc to the agent (stops the current turn) |
| POST | `/v1/agents/{id}/dismiss` | – | `204` — stops the agent if still running and removes it from the fleet |
| POST | `/v1/agents/{id}/move` | `{"slot": 9}` | `204` — puts the agent at board position 0..255; free positions are fine (the board can have gaps), and an agent already there swaps into the mover's old position. Used by drag-and-drop on the web and the panel |
| POST | `/v1/agents/{id}/attention` | `{"slot": 3}` | `204`: moves the agent to spot 1..16 of the ["Needs you" grid](#the-needs-you-grid); an agent already there swaps into the mover's old spot (or waits for a spot, when the mover had none). The new spot is also the one it gets back when it returns. `409` when the agent isn't on the grid. Used by drag-and-drop on the web's "Needs you" screen |
| GET | `/v1/live` | – | `200` `{"sessions": [{"sessionId", "title", "cwd", "folder", "started", "onBoard", "background"}]}` — active Claude sessions on this machine that agentctl didn't start: in terminals, or in the background (`claude --bg`, the Claude desktop app) |
| POST | `/v1/agents/{id}/hat` | `{"shape": "cap", "color": "teal"}` (`color` optional), `{"shape": "none"}`, or `{"auto": true}` | `204` — picks the hat of the agent's working folder (every agent working there wears it), or back to the automatic one; stored in `config.json` `"hats"` |
| GET | `/v1/hats` | – | `200` `{"shapes": […], "colors": […], "overrides": {"<folder>": {"shape", "color"}}}` |
| POST | `/v1/hats` | `{"folder": "/Users/sam/dev/app", "shape", "color"}` or `{"folder", "auto": true}` | `204` — the same, by folder |
| POST | `/v1/live/{session}/add` | `{"slot": 9}` (optional) | `204` — puts that session on the deck, watched (`external: true`, `tool: "claude"`): status, context, cost and subagents from its transcript; answer, interrupt and resume return an error; dismiss takes it off the deck. It stays added: it comes back whenever it runs |
| POST | `/v1/restore` | `{"ids": ["k3f9a2"]}` (optional) | `200` `{"results": [{"id", "title", "action": "resumed\|relaunched\|removed\|failed", "error"}]}`: brings back the listed agents with `lost: true`, or every one when `ids` is missing or empty: Claude agents on their own conversation, other tools fresh in their folder, each in its old slot. A listed id that isn't lost comes back `failed` with the reason |
| POST | `/v1/stash` | `{"all": true}`, `{"ids": ["k3f9a2", …]}` or `{"ids": []}` | `204`: the magic trick ([features](features.md#magic-trick)), from its receiver: take the agents the giver shows (`all`, at most 16) or these, or give them back (`[]`; this computer may give them back too). While taken, the giver leaves them out of its state; every other screen is unchanged. Given back by itself 30 s after the receiver goes quiet (it repeats itself every 5 s). `409` when the trick is off, `403` from a device that isn't its receiver |
| POST | `/v1/magic/view` | `{"ids": ["k3f9a2", …]}` | `204`: from the magic trick's giver, the agents it shows now, in order (at most 16): what the next take takes. From anyone else it is ignored |
| POST | `/v1/order` | `{"ids": ["k3f9a2", "h0m3l4", …]}` | `204` — compacts: puts those agents in slots 0..n-1 in that order (others keep their order after them) |
| POST | `/v1/agents/{id}/resume` | – | `204` — restarts an exited Claude agent (`resumable: true`) on its previous conversation, same slot |
| POST | `/v1/agents/{id}/pet/hatch` | – | `204`: hatches the agent's pet egg that is ready (`pet.ready`), once someone has seen it: the web does this when you open the agent or its pet. It gets its name, level and mystery hat, and every screen sees it. `409` when the egg isn't ready, has hatched already, or Agent pets is off; `404` unknown agent |
| GET | `/v1/accounts` | – | `200` `{"accounts": [{"name": "work", "color": "yellow", "default": true}]}` — the Claude accounts agents can run in (`config.json` `"accounts"`); empty while only one is set up |
| GET | `/v1/machines` | – | `200` `{"machines": [{"name": "attic", "reachable": true, "rttMs": 38, "version": "0.6.0", "waiting": 0}]}`: the other machines of a multi-node workspace ([Machines](#machines-multi-node)); one that can't be reached has `"reachable": false` and `"awaySince"` (and `"oneWay": true` when it reaches this machine but this machine can't reach it), and screens call it "out of reach". `waiting` is how many calls wait in this machine's outbox for it. Empty without a workspace. `/v1/events` sends `event: machines` with the same body when one changes |
| POST | `/v1/agents/{id}/handoff` | `{"account": "personal"}` | `200` `{"id": "k3f9a2"}` — continues a Claude session in another account, for when one runs out of usage: its transcript is copied into that account's folder and Claude resumes it there. An agent the deck started stops and comes back in the same slot (same `id`); a watched session keeps running in its own terminal and the copy starts as a new agent (its `id`) |
| GET | `/v1/firmware/{board}/{version}` | – | `200` the app image (`application/octet-stream`, `ETag` and `X-Firmware-SHA256` its SHA-256); `206` for a `Range` request. **Network listener only, Deck Link boards only**: the board's certificate must belong to a board whose type runs that board's firmware (`403` otherwise), `503` while the service has no firmware catalog, `404` for a version it doesn't have. Every request is audited. A board fetches it after the deck's `FirmwareOffer` ([link/protocol.md](link/protocol.md#firmware-updates-over-wi-fi)); it is board management, not a command, so it has no Deck Link command of its own |

Errors are `{"error": "message"}` with a 4xx/5xx status.

### `/v1/events`

`text/event-stream`. On connect the server sends one `state` event, then another `state`
event after every change (debounced ~150 ms), and a `: ping` comment every 15 s.
Clients reconnect with backoff (1 s → 10 s) and treat >40 s without bytes as dead.

```
event: state
data: {...State...}

```

The full state is small (≤ a few KB per agent), so there are no deltas.

## Types

```jsonc
// State
{
  "server": { "name": "workstation", "version": "0.1.0", "time": "2026-10-08T01:02:03Z" },
  "agents": [ /* Agent, ordered by slot */ ],
  "limits": [ /* Limits, see "Usage limits"; omitted until a tool has reported */ ]
}

// Agent
{
  "id": "k3f9a2",                 // stable, [a-z0-9]{6}
  "slot": 0,                      // 0-based board position, stable for the agent's life; gaps allowed
  "attentionSlot": 3,             // its spot on the "Needs you" grid, 1..16 (4×4, by rows); 0 when it isn't there
  "title": "checkout-api",          // user-facing name (folder name by default)
  "aiTitle": "Fix refresh token race", // Claude's own session title, may be ""
  "tool": "claude",               // claude | codex | gemini | shell
  "status": "running",            // starting | running | waiting | idle | error | exited
  "statusSince": "2026-10-08T00:51:00Z",
  "cwd": "/Users/x/dev/checkout-api",
  "folder": "checkout-api",
  "branch": "main",               // may be ""
  "model": "claude-opus-5-5",     // may be ""
  "modelLabel": "opus 5.5",       // short display form
  "activity": { "tool": "Edit", "detail": "src/auth/session.ts" }, // or null; only while running. Besides
                                  // Claude's tools: "Compact" while compacting, "Task" for subagents at work
  "lastPrompt": "fix the refresh-token race in session.ts …",      // truncated to 1000 chars (boards: 160)
  "lastAnswer": "Fixed the race: the token check now runs after login …", // its reply that ended its latest
                                  // finished turn, as plain text (Markdown marks taken out, one line), truncated to
                                  // 1000 chars (boards: 160); "" until it has finished a turn with text. Claude: the
                                  // text after the turn's last tool call in its transcript; Codex: the turn's final
                                  // message. An interrupted turn keeps the answer before it. Clients show it in place
                                  // of lastPrompt once the agent is idle or has exited
  "lastAnswerAt": "2026-10-08T00:48:10Z", // omitted until there is an answer: when it gave it
  "machine": "studio",            // multi-node: the machine it runs on; omitted without other machines
  "machineTag": "s",              // another machine's agent only: its id here is "k3f9a2@s" (see Machines)
  "reachable": true,              // false: its machine is out of reach, this is its last known state (show it grey);
                                  // always true for this machine's own agents
  "waiting": null,                // Prompt, only when status == "waiting"
  "error": null,                  // { "message": "api 529 overloaded" } only when status == "error"
  "tokens": { "input": 1200, "output": 84000, "cacheRead": 3100000, "cacheWrite": 210000 },
  "context": { "used": 410000, "window": 1000000 }, // used = last request's prompt size
  "costUsd": 4.12,                // estimate from public list prices
  "turns": 27,                    // user prompts in this session
  "focused": false,               // true when its terminal is the front iTerm tab on the Mac
  "attached": true,               // a terminal is currently showing it
  "resumable": false,             // exited Claude agent that /resume can bring back
  "lost": false,                  // omitted when false: ended with the tmux server (crash, reboot), not by itself; POST /v1/restore brings it back
  "unseen": false,                // finished a turn nobody has looked at yet ("hungry"); cleared when its terminal is focused or it gets a new prompt
  "external": false,              // mirrored from another app (a Codex app thread): focus opens it there, dismiss hides it; answer/interrupt/resume return an error
  "app": "orca",                  // omitted for agentctl's own: the app an external agent runs in: "orca" (the Orca app), "herdr" or "cmux";
                                  // focus switches to its terminal there, answer and interrupt work; dismiss hides it until it's active
  "hat": { "shape": "propeller", "color": "blue", "auto": true }, // omitted when none: the pixel hat for its working folder;
                                  // shape: hard hat, cap, beanie, helmet, wizard, beret, chef, crown, headphones,
                                  // propeller, top hat, cowboy, bandana · color: teal, blue, yellow, green, purple,
                                  // pink, sky, ink · auto: picked by FNV-1a of the folder (shape = h mod 13,
                                  // colour = (h >> 8) mod 8), false when chosen by hand
  "account": { "name": "work", "color": "yellow" }, // omitted while only one Claude account is set up:
                                  // the account (Claude config folder) the session runs in; color is a hat colour
  "project": { "id": "p3f9a2c1d", "name": "checkout" }, // omitted when none: the project whose folder holds
                                  // its working folder (the folder itself or anything inside it, a worktree
                                  // too, by whole path segments); when folders of several projects hold it,
                                  // the deepest wins (~/dev/app/ios beats ~/dev/app). See /admin/v1/projects
  "projectFolder": "/Users/x/dev/checkout-api", // omitted when none: the project folder it matched, in full
  "queued": 0,                    // prompts waiting to be typed in once its turn ends (POST /v1/agents/{id}/prompt, "mode": "queue")
  "slowed": false,                // in background mode while the computer is busy (the CPU guard, macOS only):
                                  // efficiency cores and slower disk; Full speed undoes it (/admin/v1/cpu/full-speed/{id})
  "slowedByYou": false,           // slowed with Slow it (/admin/v1/cpu/slow/{id}), not by the guard's own pick
  "cpu": 34.5,                    // omitted unless the computer is busy: percent of the whole computer (100: every core)
                                  // used by every process on its terminal, from the guard's last look (every 30 s).
                                  // Only agents whose terminal the deck knows (see /admin/v1/cpu)
  "pet": {                        // omitted while Agent pets is off (it is on by default; Settings > General): the agent's pet
    "name": "Nib",                // made up when it hatches; "" while an egg
    "stage": "kid",               // egg | baby | kid | grown | strong | mighty | legend, from the level
    "level": 6,                   // 0 while an egg; never goes down
    "ate": 160000,                // tokens eaten, all time: input + output, not cache reads or writes
    "levelFrom": 152588,          // ate where the current level started (0 for an egg): with nextAt, a progress bar
    "nextAt": 190735,             // ate that reaches the next level (for an egg: that makes it ready)
    "hearts": 3,                  // 0..4
    "mood": "fed",                // fed | hungry | weak | asleep (hibernating)
    "ready": false,               // an egg that has eaten enough: it hatches when someone sees it (POST …/pet/hatch)
    "hat": { "shape": "devil horns", "color": "teal" }, // its mystery hat, rolled when it hatched: a hat shape
                                  // or "devil horns" (pets only); omitted until it is a kid (level 5)
    "hatchedAt": "2026-10-07T18:20:00Z" // omitted while an egg
  },
  "subagents": [                  // omitted when none: subagents (and workflow runs, type "workflow") still
                                  // working, oldest first. While only they work (Claude's turn is over) the
                                  // agent is "running" with activity {"tool": "Task", "detail": "2 subagents working"}
    { "id": "a1f3c9", "title": "map the payment retry paths", "type": "Explore", "tool": "Grep" }
  ],
  "startedAt": "2026-10-08T00:13:00Z",
  "updatedAt": "2026-10-08T00:51:02Z",   // any change to this record
  "lastActive": "2026-10-08T00:50:41Z"   // omitted until known: its latest message sent to it or received from it.
                                  // Claude: the newest user or assistant line of its transcript (prompts, replies,
                                  // tool calls and results; not titles, summaries, hook or system notes, isMeta
                                  // text or subagents). Codex: the same from its rollout, and Codex's own thread
                                  // time. Orca and cmux: their own time. Shells and other tools started here:
                                  // tmux's last output (not their start-up). The service also logs it itself
                                  // when it sees a prompt, a tool call, a turn end or an answer from the deck
                                  // (herdr: while it says working). Kept across restarts, never moved back
  "outUntil": "2026-10-09T09:00:00Z"     // omitted unless its account (or, for a per-model limit, its model) is out of
                                  // usage: then when it can run again (see "Usage limits")
}

// Prompt — something the agent is blocked on
{
  "id": "p17",                    // changes every time a new prompt appears; send it back with the answer
  "kind": "permission",           // permission | question | input
  "title": "run this command?",   // one line
  "detail": "terraform apply -target=module.staging_net", // command, file path, question text…; may be multi-line
  "context": "bash · ~/dev/infra-network/terraform",
  "options": [                    // empty for kind == "input" (free text: use focus instead)
    { "key": "1", "label": "yes", "primary": true },
    { "key": "2", "label": "yes, and don't ask again for terraform" },
    { "key": "3", "label": "no" }
  ]
}

// Option — "selected": true marks a ticked answer of a pick-any question (omitted otherwise)
{ "key": "2", "label": "cheese", "selected": true }
```

A question with several parts (Claude's form: more than one question, or one where you can pick more
than one answer) comes one step at a time, each with a new `id`:

- each question in turn, `kind: "question"`, with `context` like `"size · question 2 of 3"`. Answering
  picks and moves to the next question.
- a pick-any question (`context` ends in `"pick any"`) lists its answers with `selected` on the ticked
  ones; answering one ticks or unticks it and sends a new prompt with the ticks updated. Its last
  option, `"next — …"`, moves on.
- the review: `title: "submit these answers?"`, the answers in `detail` (one per line), options
  `1` submit answers and `2` cancel.

Free text ("type something") has no option key. The web page sends it with
`POST /v1/agents/{id}/prompt` and `"interrupt": true`: Esc closes the question, then the text goes in
as the next prompt. An answer typed at the terminal moves the deck's prompt along with it (an older step's answer gets `409`), and the prompt clears once Claude has the
answers or the form is cancelled.

Status meanings (what the tiles show):

| status | meaning | tile |
|---|---|---|
| `starting` | launched, Claude not ready yet | dim critter, "starting" |
| `running` | working on a turn | ink critter walking, `activity` + context % |
| `waiting` | blocked on the user (`waiting` set) | **full accent tile**, "?" |
| `idle` | turn finished, waiting for a new prompt | dim critter asleep |
| `error` | API error or crashed | accent outline, X eyes, "!" |
| `exited` | process gone; stays 10 min (resumable), then moves to the CLI history (`agentctl resume`) | dim, hollow |

### Usage limits

`limits` says how much of each account's usage is gone, for direct use of Claude Code and Codex. The
deck fetches nothing: the numbers are what the tools report themselves, and they move only while an
agent in that account runs.

- **Claude Code:** the agents the deck starts run `agentctl statusline` as their status line (with
  `usageEverySession` on, every Claude session does: see `/admin/v1/settings`). It hands
  Claude Code's `rate_limits` to the service, then runs the status line the project or the account has
  (`.claude/settings.local.json`, `.claude/settings.json`, then the account's `settings.json`) with the
  same input and passes its output on. Claude Code runs it often; the service hears from it only when
  the account's numbers changed, or every 5 minutes while they don't. Claude Code reports the week (`seven_day`), a 5-hour window
  (`five_hour`, kept but `hidden`) and, behind a Claude apps gateway, `spend`. Per-model weekly limits
  are not in that report: the service learns of one when Claude Code writes "You've hit your Fable
  limit · resets …" into a transcript, and keeps it until that time.
- **Codex:** `rate_limits` on the `token_count` events of its newest rollout, per `limit_id`.

```jsonc
// Limits: one account in one tool
{
  "tool": "claude",               // claude | codex
  "account": "work",              // the account's name; omitted with one account, and for Codex
  "plan": "pro",                  // omitted when the tool doesn't say
  "level": "near",                // the worst shown window: ok | near | low | out (a per-model hit counts as near)
  "asOf": "2026-10-08T00:50:41Z", // the tool's last report
  "source": "statusline",         // statusline | transcript | rollout
  "windows": [
    { "id": "seven_day", "label": "week", "minutes": 10080, "used": 86, "resetsAt": "2026-10-09T09:00:00Z", "level": "near" },
    { "id": "model_week:fable", "label": "Fable week", "model": "fable", "used": 100, "hit": true,
      "resetsAt": "2026-10-09T23:00:00Z", "level": "out" },
    { "id": "five_hour", "label": "5 hours", "minutes": 300, "used": 12, "resetsAt": "…", "level": "ok", "hidden": true }
  ]
}
```

`used` is a whole percent (a spend limit can pass 100). `level`: `ok` under 80, `near` from 80, `low`
from 95, `out` at 100 or when the tool said it stopped (`hit`). Once `resetsAt` passes, a window shows
`"reset": true` and `used: 0` until the next report; a hit is dropped. Codex buckets other than its
plan's own are `<limit_id>:<window>` and labelled with their name.

The service keeps the last report of each account in `limits.json` in its data folder (written at
most every 15 seconds, when something changed), so the numbers are still there after a restart or an
update, with their `asOf`.

### The "Needs you" grid

The service keeps one "Needs you" grid of 16 spots (4×4, numbered 1 to 16 by rows) and puts each
agent's spot in `attentionSlot`, so every screen shows the same agents in the same spots.

- **Who is on it:** an agent that is `starting`, `running` or `waiting`, or `idle` with `unseen`
  (finished a turn you haven't looked at yet). It stays 5 seconds after it stops; back within those 5
  seconds and it never left. The service sends the change when the 5 seconds run out.
- **Where:** nobody moves when another agent leaves. A newcomer takes the lowest free spot. An agent
  that was on the grid before gets its old spot back when that is free, otherwise a random free spot,
  which becomes its old spot. `POST /v1/agents/{id}/attention` moves an agent by hand.
- **More than 16:** the others wait with `attentionSlot: 0` and get spots as they free up, the one that
  came first first (then the lowest `slot`).
- **Restarts:** the old spots of agentctl's own agents are kept across a service restart, so they come
  back to the same spots. The 5 seconds after an agent stops are not kept, nor are the old spots of
  agents mirrored from other apps.
- **Smaller screens** (fewer than 16 cells) show the agents in order of their spot, lowest first, in
  the cells they have; the rest aren't shown, but the count on the "Needs you" mark includes them.
  Newcomers take the lowest free spot, so the first spots fill first. Two screens of the same size
  always show the same agents.
- **An older service** sends no `attentionSlot` (always `0`). When no agent has a spot but some need
  you, clients show those agents in deck order, without the 5 seconds and without remembered spots.

## Devices and security

**The CA.** On first start the daemon creates its own certificate authority: `ca.pem` in the data
folder (public), its EC P-256 key in the macOS Keychain (`dev.agents-deck`, item `ca-key`; a 0600 file
under `keys/` on Linux and Windows). It signs the network listener's certificate (`server-cert.pem`,
reissued when the Mac's names or addresses change) and every device's certificate.

**The listener** (`:7341`) accepts TLS 1.3 only. A connection may come without a client certificate,
but then the only thing it can do is pair. With one, the certificate must chain to the deck's CA and
belong to an active device in `devices.json`; a revoked device fails the handshake.

**Scopes.** Each device has one:

| scope | may |
|---|---|
| `view` | `GET /v1/state`, `/v1/events`, `/v1/hats`, `/v1/accounts`, `/v1/agents/{id}/queue` |
| `act` | also answer, send and queue prompts (and cancel queued ones), focus, interrupt, move, order, hats |
| `admin` | also dismiss, resume, hand over to another account, restore, `GET /v1/live`, add a live session |

A request beyond the device's scope gets `403` with the command that would raise it.

**Browsers on the network (this fork).** A browser can't present a certificate it made itself, so a
phone's browser pairs with the same one-time code instead: `POST /v1/pair/browser {"code"}` (no client
certificate; `Origin` must be the page's own) answers `{"name", "scope"}` and sets the cookie
`adeck_browser=<name>:<token>` (`Secure`, `HttpOnly`, `SameSite=Strict`, one year). The device is of kind
`browser`; only the token's SHA-256 is kept in `devices.json`. With the cookie and no certificate, a
request is that device: the same scope check, audit log and revocation; writes need `Origin:
https://<host>`; `/v1/link`, `/v1/firmware/`, `/node/v1/` and `/admin/v1` are refused. The listener also
serves the phone page (`/`, `phone.*`, `deck-core.js`, `pets.js`, `pet-poses.js`, `settings.css`,
`fonts/`) to anyone: those files hold no data. This is weaker than a device certificate (a copied cookie
works until revoked), which is why upstream doesn't do it.

**Pairing.** Two ways:

- `agentctl pair desk-panel --bundle panel.json` makes the device's key and certificate on the Mac and
  writes a bundle to copy to the device once (over SSH, or pasted into the panel's setup page):

  ```json
  { "name": "desk-panel", "url": "https://my-mac.local:7341", "ca": "-----BEGIN CERTIFICATE-----…",
    "fingerprint": "sha256:AB:CD:…", "cert": "-----BEGIN CERTIFICATE-----…", "key": "-----BEGIN PRIVATE KEY-----…" }
  ```

  Clients verify the server against `ca`; `fingerprint` (the listener's own certificate) is accepted
  when the host name isn't one the certificate covers.
- `agentctl pair phone` prints a one-time code (2 minutes, single use). The device makes its own
  EC P-256 or P-384 key and sends `POST /v1/pair {"code", "csr"}` (the CSR in PEM) without a client
  certificate; the answer is `{"name", "cert", "ca"}`. Its private key never leaves it.

Pairing a name again replaces its certificate. `agentctl devices` lists everything paired, and how
each board is connected right now (USB, Wi-Fi or Bluetooth);
`agentctl devices revoke|approve|remove <name>` and `agentctl devices scope <name> <scope>` manage them.

**Audit.** Every request that changes something is appended to `audit.log` as one JSON line:
`{"time", "device", "action": "POST /v1/agents/k3f9a2/answer", "status": 204}`; firmware downloads
(`GET /v1/firmware/…`) are recorded too, with the byte range in `detail`; the web dashboard is
`web`, the unix socket `local`, an MCP token `mcp:<name>` (and `"action": "start agent"` for MCP's
`start_agent`).

### Machines (multi-node)

Machines of one workspace trust each other the way a phone trusts the Mac: each is a device of kind
`node` in the other's `devices.json`, with a client certificate from the other's CA. Nothing new is
opened: the same `:7341` listener, TLS 1.3, a device certificate on every request; the dashboards stay
on `127.0.0.1`, and `/admin/v1` and MCP are never on the network.

**Joining.** `agentctl machines invite` on a member prints a one-time code (5 minutes, single use),
`ABCDE-FGHIJ-3D1F9A0C55E2B7A1`: a secret, then the first 16 hex digits of the member's CA fingerprint.
`agentctl machines join <address>[:7341] <code>` on the new machine then:

1. fetches the member's CA (`GET /node/v1/ca`, no certificate) and checks it against the code, and that
   the listener's certificate is signed by it; a mismatch stops before the secret is sent;
2. sends `POST /node/v1/join {"code", "name", "csr", "ca", "port"}` (no certificate, pinned to that
   CA): the member signs the new machine's certificate request, adds it as a node and answers
   `{"name", "cert", "csr"}`;
3. signs the member's request with its own CA and adds the member as a node;
4. hands it that certificate: `POST /node/v1/join/finish {"cert"}`, now with its own certificate.

Each machine keeps the other in `machines.json` (0600): its address, its CA (the listener is checked
against it, not against its host name) and the certificate and key this machine holds there. Machine
names are the host name, or `machineName` in `config.json` (lowercase letters, digits and dashes).

**Scope.** A machine that joins gets one scope on the other, `admin` for now (start, stop and move
agents), and is checked against it on `/v1` like any device. It comes from one setting in the code
(`devices.NodeJoinScope`).

**Removing.** `agentctl machines remove <name>` forgets a machine and tells it (`POST
/node/v1/leave`) when it can be reached, so it forgets this one too; `agentctl machines leave` does
that for every machine. A removed machine's next request fails the TLS check. Joins and removals
are in `audit.log` (`"action": "join"`, `"remove"`).

| method | path | who | what |
|---|---|---|---|
| GET | `/node/v1/ca` | anyone | `{"name", "version", "ca"}`: the CA a join is checked against |
| POST | `/node/v1/join` | anyone with a join code | see above; `401` for an expired, used or wrong code |
| POST | `/node/v1/join/finish` | the machine that just joined | `{"cert"}`: this machine's certificate there |
| GET | `/node/v1/hello` | nodes | `{"name", "version", "fingerprint"}` |
| POST | `/node/v1/leave` | nodes | the caller forgot this machine; it is forgotten here too |
| POST | `/node/v1/index` | nodes | `{"epoch", "from", "seq", "full", "agents", "removed"}`: the sender's agents (see "Every agent, every machine"); answers `{"epoch", "seq"}`, the seq this machine has |
| POST | `/node/v1/act` | nodes | one call, now: `{"key", "by", "method", "path", "body"}` → `{"key", "code", "body", "at"}`; the same keys as the outbox, so a call runs once however it came |
| POST | `/node/v1/outbox` | nodes | `{"calls": [{"key", "seq", "by", "at", "method", "path", "body"}]}`, oldest first: run in order, each as the caller's `/v1` request (its scope, the audit log with who asked); a key seen before gets its first answer again. Answers `{"answers": [{"key", "code", "body", "at"}]}` |

**The link.** Every machine keeps a connection to every other one: it dials the other's listener
(the address in `machines.json`, the other's CA pinned, its own node certificate), sends a heartbeat
(`GET /node/v1/hello`) every 10 seconds and keeps the connection open. Each pair of machines has
two connections, one per direction; each carries what its dialer sends. A machine is reachable while
this machine's own heartbeat to it answered in the last 40 seconds (so this machine's calls for it can
go); after that it is "out of reach" (the one word every screen uses for it). If it still calls this
machine while this one can't reach it, `oneWay` is true: on a routed network, its port 7341 may be
closed. Reconnecting waits 1 second, doubling up to 60. Nothing on
a machine waits for the link: its own agents, screens and API go on as before.

**The outbox.** A call for another machine waits on disk (`outbox/<machine>/` in the data folder, in
order, a key each) until that machine is reachable, then goes out, oldest first, in batches of 50 over
`POST /node/v1/outbox`. Calls survive a restart; a call can be taken back until it goes. The other
machine runs each call once: it keeps the keys it ran (and their answers) for 7 days, so a call sent
again after a dropped connection gets its first answer. Answers are kept for their caller for a day.

**Every agent, every machine.** Each machine is the only writer of its own agents' records and sends
them to the others over its own connection (`POST /node/v1/index`): the full set first, then what
changed, each change numbered (`seq`), so a reconnect sends only what the other machine doesn't have
yet (it answers with the `seq` it has; a machine that restarted starts over with the full set). The
other machines keep a read-only copy (`remote-agents/<machine>.json`): transcripts, queues and screens
are not copied. A record that claims an agent of the receiving machine is ignored. In `/v1/state`,
Deck Link and `agentctl ls`, another machine's agents come after this machine's own, with `machine`,
`machineTag` and an id of `<id>@<tag>` (the tag is the machine's first letter, longer when two
machines share one); while their machine is out of reach they stay, `"reachable": false`, with their
last known state. `agentctl ls` gets a MACHINE column once another machine has joined, and `--on
<machine>`.

**Acting on another machine's agent.** Every `/v1/agents/<id>@<tag>/…` call (answer, prompt and the
queue, interrupt, stop, rename; reading its queue too) is checked against the caller's scope on this
machine, then sent to the machine that runs the agent as the same call on its own id, over this
machine's connection (`POST /node/v1/act`). There it runs with that machine's normal checks, against
the scope this machine has there, and the answer comes back as if the agent were here: the same
status codes and errors (`409` for an answer to a question that has moved on). When that machine is
out of reach, the call waits in this machine's outbox and the caller gets `202 {"waiting": "<machine>",
"position": 2, "key": "…"}`; it goes out in order when the machine is back, and its answer is kept
under its key (`agentctl machines waiting` lists waiting calls and recent answers; `agentctl machines
cancel <key>` takes one back before it goes). Reading (`GET`) never waits: `503` while the machine is
out of reach. Both machines' audit logs record the call and who asked (`<caller>@<machine>`).

**State and events.** `GET /v1/machines` says, per machine, whether it is `reachable` (with `rttMs`),
since when it isn't (`awaySince`), its version and how many calls wait for it; `/v1/events` sends
`event: machines` with the same body when that changes. With `"onAway": "ask"` (the default in
`config.json`; `"nothing"` turns it off), it also sends `event: machine.ask` with `{"machine",
"since"}` once per absence, 10 minutes after a machine went out of reach.

Every other device (a board, a phone) gets `403` on `/node/v1`; none of it is on `127.0.0.1:7340` or
the unix socket. On a Linux machine with a firewall, port 7341 must be open for other machines to join
or reach it (on NixOS, `networking.firewall.allowedTCPPorts = [ 7341 ];`).

## Management API (`/admin/v1`)

The calls the Settings page and `agentctl` use to run this computer's deck: settings, devices,
projects, MCP tokens and diagnostics.

**Where it is served.** On the unix socket, and on the loopback dashboard (`127.0.0.1:7340`) behind
the same session cookie, `Host` check and `Origin` check as `/v1`. **Never on the network listener**:
`:7341` answers 404 to every `/admin/` path, whatever the device's certificate or scope
(`TestAdminNeverOnNetwork`). No phone can change settings or read diagnostics.

The admin package checks this table against its own routes (`TestDocsListEveryCall`).

| method | admin path | body | result |
|---|---|---|---|
| GET | `/admin/v1/system` | – | `{"version", "platform", "install", "started", "devices": {"online", "total"}, "cpu"}`: `install` is `brew` or `""` |
| GET | `/admin/v1/settings` | – | every setting as one document: `startAtLogin` (`null` where there is none), `trayAtLogin` (Linux, when the tray app is installed), `notifications` (`off`, `attention`, `finished`), `sound`, `restore` (`ask`, `auto`), `updates` (`notify`, `auto`, `off`), `usageEverySession` (off by default: with it on, the deck's status line is in every Claude account's own `settings.json`, so sessions started outside the deck report their usage limits too; the status line it replaced is kept and still runs, and turning it off puts it back; a `settings.json` that changed can't be read is left alone and named in `message`), `pets` (Agent pets, on unless turned off), `network`, `networkRunning`, `wifi.ssid`, `cli`, `cpuGuard` (`{"on", "limit", "for", "hold", "slow", "schedule", "override"}`, default `{"on": true, "limit": 80, "for": "2m", "hold": true, "slow": true, "schedule": {"on": false, "blocks": []}}`; `limit` 60 to 95, `for` `1m`, `2m` or `5m`; `slow`: while busy, the heaviest agent goes in background mode, macOS only; see `/admin/v1/cpu/slow/{id}`. `schedule.blocks` (at most 50) are `{"days": ["mon", …, "sun"], "from": "09:00", "to": "18:00", "limit": 60}`: other limits for parts of the week, on the computer's local clock, repeating every week; times on the half hour (`to` may be `"24:00"`), a `to` before `from` runs past midnight, limits 60 to 95 in fives, no two blocks covering the same time; `limit` is the limit for the rest of the week. `override` is `{"limit", "until", "by", "at"}`: a limit picked by hand, in use until `until`, then the schedule again; absent when there is none. The limit in use: an override not over yet, else the block covering now, else `limit`; looked at every minute) |
| PATCH | `/admin/v1/settings` | any of those keys; `cpuGuard` with only the keys that change | `{"settings", "message", "restartNeeded", "sent"}`. A new `cpuGuard` applies at once. With the schedule on, `cpuGuard.limit` alone is a limit picked by hand (an override by `Settings` until the schedule's next change); with `schedule` in the same patch it is the limit for the rest of the week. `"override": {"limit", "until", "by"}` picks one directly (`until` at most a week ahead; without it, the schedule's next change, or the plain limit while the schedule is off); `"override": null` is Back to schedule; turning the schedule off ends an override. A refused schedule answers `400` with what is wrong, naming the blocks that overlap. The Wi-Fi password goes to the OS secret store and to boards on USB or Bluetooth; it is never returned, logged or audited. Start at login registers or removes the service (and the Linux tray app's autostart entry) after answering, since that restarts or stops the service |
| POST | `/admin/v1/restart` | – | `202`: restarts the service through what starts it at login |
| POST | `/admin/v1/cli` | `{"installed": true\|false}` | adds or removes `~/.local/bin/agentctl` (a link to this agentctl; never a file it didn't make) |
| POST | `/admin/v1/open-data-folder` | – | `204`: shows the data folder in the file manager on this computer |
| GET | `/admin/v1/agents` | – | `{"tools": [{"id", "name", "found", "on", "agents", "state", "detail", "note"}], "accounts": [{"name", "color", "default", "agents", "costUsd"}], "colors"}` |
| POST | `/admin/v1/accounts/{name}/color` | `{"color"}` | `204` |
| POST | `/admin/v1/accounts/{name}/default` | – | `204`: new agents start in this account, as `agentctl accounts default <name>` does; `404` for an account that isn't set up |
| GET | `/admin/v1/projects` | – | `{"projects": [{"id", "name", "folders", "folder", "paths", "path", "tool", "account", "hat": {"shape", "color"}}], "tools", "canStart"}`: what you start agents in (`projects.json` in the data folder), each one or more folders (at most 20). `id` stays the same through renames. `folders` are as written (`~/` allowed), `paths` the same in full; `folder` and `path` are the first, where agents start by default. `tool` is `claude`, `codex` or `shell` (empty: claude), `account` a Claude account (empty: the default), `hat` empty for the folder's own; `canStart` is false where this service can't start agents (demo mode). Each agent on `/v1` carries the project it works in (`project`, `projectFolder`): the deepest project folder that holds its working folder. A folder belongs to one project; a `projects.json` from an older version where two projects list the same folder still loads, and the first in the list gets that folder's agents |
| POST | `/admin/v1/projects` | `{"name", "folders", "tool", "account", "hat"}` (`"folder"` alone: one folder) | the project as kept. Repeated folders are dropped. `400` for an empty or long name (40 characters), no folder or more than 20, a folder that isn't a full path to a folder on this computer (`~/` is allowed), an unknown tool, account or hat; `409` for a name that is taken (names compare without case), or a folder another project has already (the error names it; `~/` and the full path are the same folder). A folder inside another project's folder is fine: its agents are the deeper project's |
| GET | `/admin/v1/projects/{name}/today` | `{name}` is the project's name (any case) or id | `{"project": {"id", "name"}, "since", "folders": [{"folder", "path", "agents": [{"id", "name", "status", "worktree"}], "activeMin"}]}`: the project's day so far. `since` is midnight on this computer's clock. A folder per project folder, in the project's order (`folder` as written, `path` in full), with the agents working in it now, in the deck's order: the agents whose project folder it is (the deepest wins, as on `/v1`). `worktree` is the git worktree inside the folder an agent works in, relative to it (omitted for the folder's own checkout). `activeMin` is the minutes the folder's agents spent `running` today, agents removed today included, from the status changes the service saw (it reads no transcripts). `404` for an unknown project |
| POST | `/admin/v1/projects/{name}/{action}` | `{name}` is the project's name or id. `update` the whole project (it may change its name, not its id; refused like adding it, `409` for a folder another project has); `remove`; `start` `{"prompt", "tool", "account", "folder"}` | `update`: the project; `remove`: `204`; `start`: `202` `{"id", "project", "folder", "tool", "prompted"}`: starts an agent in the project's first folder (`folder` picks another of its folders; `400` for one that isn't) with the project's tool and account (`tool` and `account` pick others for this agent), titled with the project's name, and sends `prompt` once it is ready. `503` where agents can't be started |
| GET | `/admin/v1/devices` | – | `{"devices": [{"id", "name", "kind", "scope", "state", "online", "connection", "lastSeen", "created"}]}`: kind `browser`, `network` or `node` |
| POST | `/admin/v1/devices/{id}/{action}` | `revoke`, `remove`; `scope` `{"scope"}`; `rename` `{"name"}` | `204`; `404` for no such device or action |
| POST | `/admin/v1/pair` | `{"name", "scope"}` | a one-time pairing code, as `agentctl pair` gives |
| GET | `/admin/v1/jobs` | – | `{"jobs": […]}`, newest first (kept in memory, the last 50) |
| GET | `/admin/v1/jobs/{id}` | – | `{"id", "kind": "flash"\|"board-update"\|"app-update"\|"bluetooth-add", "state": "running"\|"done"\|"failed"\|"cancelled", "percent", "stage", "message", "error", "bootHelp", "steps", "done", "total", "file", "source"}` (`source` `local`: a build made on this computer) |
| POST | `/admin/v1/jobs/{id}/cancel` | – | `202` |
| GET | `/admin/v1/events` | – | Server-Sent Events: `job` (a Job, on every change) and `system` (as `GET /admin/v1/system`, every 10 seconds and after a job ends) |
| GET | `/admin/v1/mcp` | – | `{"tokens": [{"name", "scope", "created", "lastUsed", "revoked"}], "url", "agentctl"}`: the MCP tokens (never their secrets or hashes), the HTTP endpoint (`http://127.0.0.1:7340/mcp`) and the agentctl the stdio transport runs |
| POST | `/admin/v1/mcp/tokens` | `{"name", "scope"}` (`scope` `act` when left out) | `{"token", "name", "scope", "url", "commands": {"http", "stdio"}}`: a new token, `adk_` and 64 hex digits, returned this once (only its SHA-256 is kept), with the `claude mcp add` commands for both transports. `400` for a bad name or scope, or an active token of the same name |
| POST | `/admin/v1/mcp/tokens/{name}/{action}` | `revoke` or `remove` | `204`: `revoke` stops the token at once (it stays listed, revoked; its hash is dropped); `remove` forgets it. `404` for no such token |
| GET | `/admin/v1/diagnostics` | – | `{"report", "log", "uptime", "agents", "boardsOnline", "boards", "dataDir", "logFile"}`: the report holds versions, the platform, counts and board models; the log's last lines have home paths, folders, quoted text, agent, device, account, user, host and network names and addresses left out. `dataDir` and `logFile` are for this computer's page, not the report |
| GET | `/admin/v1/cpu` | `?top=N` (optional) | `{"budget", "last1", "last10", "last60", "sinceStart", "machine", "top"}`: the service's CPU use, each span `{"minutes", "percent", "service", "children", "helpers": [{"program", "runs", "percent"}]}` in percent of one core (the helpers: the programs it runs with a time limit, biggest first). A span shows once the service has run that long. Over the budget (2%) for 10 minutes, the log says so, at most every 10 minutes. `machine` is how busy the whole computer is, in percent of all its cores (100: every core busy): `{"available", "why", "cores", "now", "last1", "last2", "last10"}`, `now` the last 5 s, each average once there are readings that far back; `available` is false, with `why`, where nothing reads it (only macOS, Linux and Windows do) or there is no reading from the last 15 s. With `top`, `top` is `{"available", "why", "users": [{"kind", "name", "agent", "percent", "processes", "commands"}]}`: the N biggest users (at most 50), in percent of the whole computer, from one `ps` run for this request. `kind` is `agent` (every process on the agent's terminal; only agents the deck started and Claude sessions started by hand in a terminal), `deck` (the service, its helpers and any other `agentctl`, always listed) or `program` (by name; an app counts with its helpers). An agent also has `commands`, `[{"name", "percent"}]`: its 3 biggest programs on its terminal (the build or test it runs, say `xcodebuild`), from the same `ps` run; omitted when none uses any CPU. Not on Windows. `400` for an N that isn't 1 or more. `agentctl cpu [--top]` prints it, with the CPU guard's limit |
| POST | `/admin/v1/cpu/release` | – | Send them now: while the computer is busy, the CPU guard stops holding queued prompts until it is calm again; the next busy spell holds them again. Answers the guard as `cpu` in `GET /admin/v1/system`. `404` where there is no guard |
| POST | `/admin/v1/cpu/slow/{id}` | – | Slow it: while the computer is busy, puts every process on the agent's terminal in macOS background mode (`PRIO_DARWIN_BG`, as `taskpolicy -b`: efficiency cores, slower disk), and again every 30 s for the processes it starts, until the computer is calm, Full speed, the agent ends or the service stops. With `cpuGuard.slow` on, the guard does the same by itself on entering busy for the heaviest agent using at least 5% of the CPU, then one more each `for` the computer stays busy, 3 at most per busy spell. Never the deck's own processes or any other program, never a nice value, a stop or a kill. Only agents whose terminal the deck knows: the ones it started and Claude sessions started by hand in a terminal (not agents in the Codex app, Orca, herdr or cmux, nor background Claude sessions). The processes it slowed are listed in `slowed.json` (pid and start time), so a start after a crash puts them back to full speed. Answers the guard as `cpu` in `GET /admin/v1/system`. `409` while the computer isn't busy or for an agent without a known terminal; `501` off macOS; `404` where there is no guard |
| POST | `/admin/v1/cpu/full-speed/{id}` | – | Full speed: takes the agent out of background mode, every process on its terminal, for the rest of this busy spell (the guard picks it again only in a later one). Answers the guard as `cpu` in `GET /admin/v1/system`. `409` for an agent that isn't slowed; `404` where there is no guard |

**Errors** are `{"error": "…"}` in plain words.

## Demo mode

`agentctl serve --demo` serves a fixed, animated fleet (the agents in `fixtures/state.json`
with statuses cycling) on both listeners, so the panel and web UI can be developed without
running real agents. `answer` / `focus` / `interrupt` are accepted and change the demo state.
The management API pretends too: made-up boards, USB ports, a release and a flasher in a folder of
its own, so Settings can be tried without touching a serial port, `config.json` or the network.
Bluetooth pretends as well: boards appear one by one while it looks, adding one walks through the
passkey step, and one weak board fails; `AGENTS_DECK_DEMO_BLUETOOTH=off`, `unauthorized` or `none`
shows Bluetooth unavailable instead.
The browser pictures in `docs/images` are taken from the demo by `node docs/tools/web-shots.mjs`, in
a data folder of its own with the network listener off ([devices.md](devices.md#pictures)).
