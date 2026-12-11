# remote-skill (rsk)

English | [简体中文](README.zh-CN.md)

`rsk` is a remote workspace for agents and scripts. Like VS Code Remote-SSH, it
turns a remote machine into a persistent working environment over ordinary SSH:
it uploads a small daemon, keeps real PTY sessions alive, and exposes commands,
files, background jobs and port forwarding through one programmable CLI.

```text
local                          server (Linux / macOS)
┌──────────────┐   ssh -T    ┌────────────────────────────────────────┐
│ rsk (CLI)    │ ──────────► │ ~/.rsk/bin/rskilld                     │
│  · host cfg  │  stdio      │   └─ __bridge ── unix socket           │
│  · embedded  │ ◄────────── │        └─ rskilld serve (routes RPC)   │
└──────────────┘             │             └─ run/sessions/*.sock     │
                             │                  ├─ keeper main         │
                             │                  │   └─ bash -l -i (pty) │
                             │                  └─ keeper build        │
                             │                      └─ bash -l -i (pty) │
                             └────────────────────────────────────────┘
```

Each session is a separate **keeper process** with its own PTY, shell and Unix
socket. The daemon only routes requests. Killing, upgrading or stopping the
daemon does not terminate the sessions that are already running.

## Why rsk

`ssh host "command"` starts a fresh shell every time. Working directory, exported
variables, shell functions, background jobs and terminal state are lost. `rsk`
keeps persistent PTY sessions and adds deterministic automation:

- `cd`, `export`, shell functions and aliases survive across commands.
- Commands continue through SSH disconnects, daemon restarts, upgrades and even
  `kill -9` of the daemon. Recent output remains available through `rsk logs`.
- Every invocation pays one lightweight SSH connection, not a full environment
  bootstrap.
- File transfer, incremental sync, background jobs, timeouts and interruptions
  are first-class operations.
- Direct remote file RPCs provide bounded reads, atomic writes, exact patches and
  JSON directory listings without polluting terminal scrollback.
- Local, reverse and SOCKS5 forwarding are supported.
- Working directory, environment, shell history and recent scrollback survive
  machine reboots through on-disk snapshots.
- Linux, macOS, FreeBSD and Windows `amd64`/`arm64` remote sessions are supported.
- Sessions are bounded by default: idle sessions are hibernated after 24 hours and
  each host defaults to at most 64 sessions.
- Background update checks only notify. `rsk upgrade` verifies an Ed25519-signed
  checksum, the client SHA-256 and the downloaded version before replacing itself.
- Agent-oriented output includes `--json`, bounded timeouts, detached jobs and
  transparent remote exit codes.

## Quick start

```powershell
# Windows: cross-compile and embed the remote daemon assets
pwsh build.ps1

# Install rsk on PATH and optionally install the Codex Agent Skill
pwsh install.ps1 -InstallSkill
```

```bash
# Linux / macOS
make
# or: ./build.sh
./install.sh --install-skill
```

Bootstrap a host. The first connection detects the remote platform, uploads the
matching daemon and starts it:

```bash
rsk up devbox --workspace ~/project
rsk up 10.0.0.5 --user ubuntu -i ~/.ssh/id_ed25519 --name gpu -p 2222
rsk doctor devbox
```

Use the stored short name afterward:

```bash
rsk exec devbox -- npm test
rsk exec devbox -- "cd services/api && go build ./..."
rsk read devbox src/main.go --offset 1 --limit 200
rsk exec devbox --detach -- "npm run dev -- --port 3000"
rsk forward devbox 3000:127.0.0.1:3000
rsk put devbox ./src /home/me/project/src --recursive
rsk get devbox /home/me/project/dist/app ./dist/app
rsk logs devbox --tail 20000
rsk status devbox
rsk version --check
rsk upgrade
rsk down devbox
```

## Commands

| Command | Purpose |
|---|---|
| `rsk up <host>` | Bootstrap a host, start the daemon and open a session |
| `rsk exec <host> [--] <cmd>` | Run a command in the persistent session |
| `rsk sh <host>` | Attach the session to the current terminal (`Ctrl-]` detaches) |
| `rsk read <host> <path>` | Read a bounded text window (`--offset/--limit/--max-bytes/--json`) |
| `rsk write <host> <path> --stdin` | Atomically write a file; overwrite is opt-in |
| `rsk patch <host> --stdin` | Validate and atomically apply a JSON patch |
| `rsk put/get` | Upload or download files/directories as tar streams |
| `rsk sync <host> <local> <remote>` | Incremental sync by size and mtime |
| `rsk fanout [--all\|--hosts a,b] -- <cmd>` | Run a command on multiple hosts in parallel |
| `rsk ls <host> [path] [--json]` | List a directory |
| `rsk ports <host>` | Show listening ports and ready-to-use forward commands |
| `rsk ps` / `rsk kill` | Inspect or stop detached jobs |
| `rsk logs <host> [--follow]` | Read or follow session terminal output |
| `rsk status <host> [--json]` | Show daemon and session state |
| `rsk prune <host> [--older-than 24h] [--dry-run]` | Stop old idle sessions in bulk |
| `rsk version [--check] [--json]` | Show build metadata; optionally check GitHub |
| `rsk upgrade [--dry-run] [--force]` | Verify and install the latest stable client |
| `rsk forward <host> <spec>` | Forward a local port to the remote target |
| `rsk forward <host> <spec> --remote` | Reverse forwarding (`ssh -R`) |
| `rsk forward <host> --socks [port]` | Local SOCKS5 proxy through the server |
| `rsk down <host>` | Stop the daemon; **sessions keep running** |
| `rsk down <host> --kill-sessions` | Stop all sessions too |
| `rsk down <host> --purge` | Stop everything and remove remote rsk state |
| `rsk hosts` / `rsk doctor` | List hosts or diagnose the full stack |

Common flags include `--session`, `--timeout`, `--wait`, `--cwd`, `--env`,
`--json`, `--detach`, `--tty`, `--inline`, SSH connection flags and `--verbose`.

`rsk up` also accepts resource limits:

```bash
rsk up devbox --idle-timeout 24h --max-sessions 64
```

Set either value to `0` to disable it. A running daemon applies changed limits
after `rsk up <host> --restart`; keeper sessions survive that restart.

See the full [CLI reference](skills/remote-workspace/reference/cli.md) and the
[release policy](docs/release-policy.md).

## Remote file primitives

These operations use a direct file RPC rather than the PTY:

```bash
rsk read devbox src/main.go --offset 120 --limit 80 --json
rsk read devbox package.json --metadata-only --json

rsk write devbox scripts/task.sh --stdin --create-parents <<'EOF'
#!/bin/sh
echo task
EOF

rsk write devbox config.txt --stdin --overwrite < config.txt
rsk ls devbox src --json
```

Patch replacements are validated before any file is changed:

```json
{
  "operations": [
    {
      "op": "replace",
      "path": "src/main.go",
      "old": "oldContext",
      "new": "newContext",
      "count": 1
    },
    {
      "op": "add",
      "path": "docs/new.md",
      "content": "# New\n",
      "mode": "0644",
      "create_parents": true
    },
    {
      "op": "delete",
      "path": "docs/old.md"
    }
  ]
}
```

```bash
rsk patch devbox --stdin --json < patch.json
```

`replace.count` must equal the exact number of matches. Use `rsk get` for binary
files and `put/get/sync` for larger trees.

## Agent Skill

[`skills/remote-workspace/`](skills/remote-workspace/) is an installable Codex
Skill that tells the model when to use `rsk`, how to bound commands, how to avoid
blocking a session, and how to handle upgrades and recovery.

```powershell
pwsh install.ps1 -InstallSkill
```

```bash
./install.sh --install-skill
```

## How it works

1. **Bootstrap:** `rsk` probes the remote platform, selects an embedded daemon,
   streams it over SSH and verifies its SHA-256.
2. **Persistent routing:** `rskilld bridge` connects SSH stdio to a Unix socket.
   If needed, it starts `rskilld serve` in a detached session.
3. **Independent keepers:** each session runs its own keeper process and socket.
   Restarted daemons adopt existing keepers.
4. **Persistent shell:** commands run in the current `bash -l -i` shell through
   the PTY. Completion uses a separate fd 3 channel, not output parsing.
5. **Framed protocol:** length-prefixed JSON messages route requests and
   multiplex output, uploads, tunnels and terminal events.
6. **Safe upgrades:** the daemon reports its binary SHA-256; clients replace only
   the daemon, not active keeper sessions.

More detail is in [docs/design.md](docs/design.md).

## Security

Password-only Windows clients can use PuTTY:

```bash
rsk login devbox
rsk up devbox
rsk logout devbox
```

Passwords are encrypted with Windows DPAPI. `plink` still exposes `-pw` in the
local process command line, so other processes under the same user can inspect it.

- Transport uses your existing SSH configuration, keys, agent, ProxyJump and 2FA.
- The remote daemon listens only on a mode-0600 Unix socket.
- Local host configuration is written with mode 0600.
- Remote commands run with the same permissions as your SSH login.
- `rsk upgrade` requires a valid Ed25519 signature and SHA-256 checksum. Automatic
  checks never install anything.

## Limitations

- Windows sessions are virtual by default: `rsk sh` is unavailable, while
  `exec`, files, logs, sync and forwarding work. `rsk exec --tty` uses ConPTY.
- PTY sessions merge stdout and stderr and may contain terminal escape sequences.
- One session runs one command at a time; use separate `--session` values for real
  parallelism.
- Idle sessions are hibernated after 24 hours and each host defaults to 64
  sessions. Busy or subscribed sessions are not reclaimed.
- A machine reboot loses processes but snapshots restore cwd, environment, history
  and recent scrollback.
- `--inline` sessions end with the daemon and are intended as a fallback mode.
- `RSK_NO_UPDATE_CHECK=1` disables automatic update notices.
- Explicit `prune`/`down --session` forget state. Automatic hibernation preserves it.

## Development and releases

```bash
go test ./...
go vet ./...
go run ./tools/pack

pwsh build.ps1 -All -SigningKey <key-file>
RSK_RELEASE_SIGNING_KEY_FILE=<key-file> ./build.sh
```

The release build produces Linux/macOS/Windows `amd64` and `arm64` clients,
`SHA256SUMS.txt` and `SHA256SUMS.txt.sig`.

```powershell
pwsh test/e2e.ps1 -Target <ip> -User <user> -Key <path-to-key>
```

Versioning, signing, assets and upgrade compatibility are defined in
[docs/release-policy.md](docs/release-policy.md).

## Repository layout

```text
cmd/rsk/                  local CLI
cmd/rskilld/              remote daemon, bridge and self-test
internal/proto/           framed protocol
internal/daemon/          PTY sessions, keepers, files and tunnels
internal/client/          SSH transport, bootstrap, RPC and forwarding
internal/transfer/        secure tar pack/unpack
internal/update/          update checks, signature verification and upgrades
internal/assets/          embedded remote daemon binaries
tools/pack/               cross-compile and embed remote daemons
tools/releasesign/        Ed25519 release checksum signing
skills/remote-workspace/  installable Agent Skill
test/e2e.ps1              end-to-end tests
docs/release-policy.md    release, update and compatibility policy
.github/workflows/        CI and tag-driven release publishing
```
