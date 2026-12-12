# deskclub

[![CI](https://github.com/ieuforu/deskclub/actions/workflows/ci.yml/badge.svg)](https://github.com/ieuforu/deskclub/actions/workflows/ci.yml)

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

## Install

Install a prebuilt single binary (macOS Apple Silicon/Intel & Linux arm64/amd64, SHA-256 verified):

```sh
curl -fsSL https://raw.githubusercontent.com/ieuforu/deskclub/main/install.sh | sh
```

Or download a binary directly from [GitHub Releases](https://github.com/ieuforu/deskclub/releases/latest).

## Quickstart

Run the interactive 5-agent demo studio immediately:

```sh
deskclub --demo
```

Watch your real local Claude Code & Codex sessions:

```sh
deskclub
```

### Build from source

Requires Go 1.26+ and pnpm (`go:embed` bundles `web/dist` into a single binary):

```sh
make build
./bin/deskclub --demo
```

### Team Room (`serve` + `join`)

On a shared host:

```sh
deskclub serve --addr :7788 --demo-room
```

On each teammate's machine:

```sh
deskclub join http://<server-host>:7788 --room studio --as alice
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
