# deskclub

A cozy lo-fi pixel studio where your **Claude Code** and **Codex** agents—and your teammates' agents—work side by side in real time.

Single Go binary with an embedded React shell and an independent `requestAnimationFrame` Canvas 2D pixel renderer.

**Live demo:** [https://deskclub.selena.ink](https://deskclub.selena.ink)

![deskclub studio demo](docs/demo.gif)

## Features

- **Local Agent Watcher**: Incrementally tails `~/.claude` and `~/.codex` sessions using PID/open-file activity checks—no wrappers or hooks required.
- **Multiplayer Team Rooms**: Host a shared relay with `deskclub serve` and let teammates join via `deskclub join <url> --room studio --as <handle>`.
- **Built-in Demo Crew (`--demo`)**: Preview a 5-agent studio immediately with interactive triggers (`Trigger Error`, `Edit Burst`, `Coffee Break`, `+ Agent`, `Reset`).
- **Warm Lo-Fi Pixel Studio**: Monitor glows by state (`Edit`, `Read`, `Run`, `Think`, `Wait`, `Err!`, `Coffee`), rising error smoke, editing sparks, espresso lounge walk-overs, sleeping studio cat, and `Record View` (`H`) for clean screen recordings.

## Privacy Model

**Code, file paths, and prompts never leave your machine.**

- `deskclub` extracts only coarse activity states (`editing`, `reading`, `running`, `thinking`, `waiting`, `error`, `idle`), safe tool verbs, approximate token deltas, and optional repo basenames.
- Pass `--private` to redact repo names to `agent-1`, `agent-2`, etc.

## Quickstart

Build the single binary (embeds `web/dist` via `go:embed`):

```sh
make build
```

Run the interactive 5-agent demo studio:

```sh
./bin/deskclub --demo
```

Watch your real local Claude Code & Codex sessions:

```sh
./bin/deskclub
```

### Team Room (`serve` + `join`)

On a shared host:

```sh
./bin/deskclub serve --addr :7788 --demo-room
```

On each teammate's machine:

```sh
./bin/deskclub join http://<server-host>:7788 --room studio --as alice
```

## Development & Tests

Run backend and frontend dev servers together (`http://127.0.0.1:5173` proxied to `:7788`):

```sh
make dev
```

Run all Go and TypeScript/Vitest checks:

```sh
make test
```

## Architecture

```
~/.claude & ~/.codex  ──▶  watcher (incremental JSONL + PID/lsof)
                                │ (sanitized AgentSnapshot)
demo simulator / join ──────────┼──▶ hub (multi-room WS relay + feed)
                                │
                                ▼
                     embedded React + Canvas 2D (480×288 pixel studio)
```
