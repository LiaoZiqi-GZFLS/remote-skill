# rsk command reference

## Common flags

Accepted by every host command:

```
--session NAME     session to use (default "main")
--user NAME        ssh user
--port N           ssh port
--identity FILE    ssh private key
--ssh-arg ARG      extra ssh option, repeatable
--env K=V          session environment, repeatable; exported into the session
--shell PATH       shell for new sessions (default /bin/bash)
--no-profile       start sessions without user rc files
--verbose, -v      trace ssh and protocol activity
--quiet, -q        suppress progress output
```

## rsk up <host>

Bootstraps the host (detects the platform, uploads `rskilld`, starts the
daemon) and opens a session. Re-running is cheap: nothing is uploaded when the
cached build still matches.

```
--workspace DIR    cd into DIR and remember it for the session
--name ALIAS       store the host under ALIAS
--idle-timeout DUR close sessions unused for DUR (default 24h; 0 disables)
--max-sessions N   maximum sessions on this host (default 64; 0 disables)
--restart          restart the remote daemon (keeper sessions survive)
--force            re-upload the daemon binary
```

Changing either limit restarts the daemon option set automatically. Existing
keepers survive that restart; on the next janitor pass, sessions beyond the
idle deadline and with no running command or subscriber are stopped. The hard
session limit applies when creating a new session, not when reusing one. Idle
reaping preserves the session snapshot so the same name restores its context.

## rsk exec <host> [flags] -- <cmd...>

Runs a shell command inside the session. Exit code of `rsk` is the remote exit
code. `--` is optional but recommended so command flags are not parsed locally.

```
--timeout DUR      interrupt after DUR (default 120s, 0 disables)
--wait DUR         wait up to DUR for a busy session (default 30s, 0 fails fast)
--cwd DIR          cd for this command (persists in the session)
--env K=V          export before this command and persist in the session
--json             print {rc, session, exec_id, cwd, duration_ms, timed_out, stdout}
--detach           start in the background, print job id, pid and log path
--stdin            feed local stdin to the command through a heredoc
--tty              run the command on a dedicated remote pty (sudo, top, editors;
                   unix ptys, and Windows via ConPTY)
```

Timeout semantics: SIGINT goes to the foreground job only. If the job refuses
to die, the daemon escalates to SIGTERM then SIGKILL, and reports
`unfinished: true` if the process still holds the terminal. The shell itself is
never killed by a timeout.

## rsk read <host> <path>

Reads a bounded UTF-8 text window directly through the file RPC. It does not
use the session PTY, so content is not added to shell scrollback.

```
--offset N         1-based first line (default 1)
--limit N          maximum lines (default 2000, 0 means no line limit)
--max-bytes N      maximum content bytes (default 1 MiB, maximum 8 MiB)
--metadata-only    return type, size, mode, mtime and binary detection only
--json             return path, metadata, content, next_offset and flags
```

`truncated` means more content exists; continue from `next_offset`. Binary files
are rejected unless `--metadata-only` is used; download them with `get`.

## rsk write <host> <path> --stdin

```
--stdin            required: read content from local stdin
--overwrite        replace an existing regular file
--create-parents   create missing parent directories
```

Content is streamed directly to the daemon, written to a temporary file in the
target directory and committed with an atomic rename. Existing files are
preserved unless `--overwrite` is explicit. Symlinks and directories are
rejected; edit the symlink target explicitly.

## rsk patch <host> --stdin

Reads a JSON patch document from stdin:

```json
{
  "operations": [
    {
      "op": "replace",
      "path": "src/main.go",
      "old": "old exact text",
      "new": "new exact text",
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

A top-level array of operations is also accepted. `count` defaults to 1 and
must equal the number of exact literal matches. All paths and matches are
validated before staging. Files are staged in their target directories, then
committed with backups and rollback, so a mismatch or commit error does not
leave partially modified files. Use `--json` for structured change output.

## rsk sh <host>

Attaches the session to your terminal (needs a TTY). `Ctrl-]` detaches,
`Ctrl-C` interrupts the foreground job, window resizes are forwarded. Unix
remotes provide this pty-backed attach; Windows remotes do not support `rsk sh`.

```
--replay BYTES     scrollback to replay first (default 64KiB)
```

## rsk put / rsk get

```
rsk put <host> <local> [remote] [--recursive] [--overwrite=false]
rsk get <host> <remote> [local] [--recursive] [--overwrite=false]
```

Naming rules, identical in both directions:

* target is an existing directory (or ends with a separator): the source is
  created inside it under its own base name
* target does not exist: the target path becomes the copy, including for
  directories

Remote paths are resolved relative to the session working directory; `~` and
absolute paths work too. Transfers stream a tar archive: permissions,
symlinks, empty directories and mtimes survive.

## rsk ls <host> [path]

```
--long, -l         include size and mtime
--json             return {path, count, entries}; entries include type,
                   symlink, size, octal mode, mode string and mtime
```

## rsk sync

```
rsk sync <host> <local-dir> <remote-dir> [--exclude GLOB]... [--delete] [--dry-run] [--json]
```

Incremental one-way sync: the server returns a manifest (size + mtime), only
changed files are packed into a single streamed tar, and `--delete` removes
remote files that no longer exist locally. Repeating a sync is a no-op;
`--dry-run` reports what would change without touching the server.

## rsk logs <host>

```
--tail BYTES       scrollback bytes to print (default 64KiB)
--follow, -f       keep streaming (Ctrl-] to stop)
```

## rsk status <host>

Prints the daemon summary, then one line per session: name, state
(`idle`/`running`/`closed`), pid, cwd and the last command's exit code.
`--json` returns the raw daemon info.

## rsk prune <host>

Stops sessions that are idle, have no live subscriber, and were last active
before the cutoff. Busy sessions are never selected.

```
--older-than DUR   inactivity cutoff (default: the host's idle timeout)
--dry-run          print matching sessions without stopping them
--json             structured result with per-session success/error
```

Recommended workflow:

```bash
rsk prune devbox --older-than 24h --dry-run
rsk prune devbox --older-than 24h
```

Prune uses the same stop operation as `rsk down --session`: the selected
sessions are explicitly forgotten rather than hibernated.

## rsk forward <host> <spec>

```
rsk forward devbox 8080                     # local 8080 -> remote 8080
rsk forward devbox 8080:3000                # local 8080 -> remote localhost:3000
rsk forward devbox 8080:db.internal:5432    # explicit remote host
rsk forward devbox 0.0.0.0:8080:localhost:3000 --bind 127.0.0.1
rsk forward devbox 8080:localhost:3000 --detach     # run in the background
rsk forward devbox --socks 1080                     # local SOCKS5 proxy (ssh -D)
rsk forward devbox 8080:localhost:3000 --remote     # ssh -R: the server listens
```

Each local connection opens one tunnel through the daemon; the remote side
dials the target from the server's network position.

With `--remote` the direction flips: the daemon listens on `<bind>:<port>` on
the server (default bind 127.0.0.1) and tunnels every accepted connection back
here, where the target is dialled on the local network. Useful for webhooks or
to let a remote host reach a service that only exists locally.

Forwards reconnect automatically after a dropped connection or a daemon
restart. `--detach` prints a pid and a log file.

## rsk ports / rsk ps / rsk kill

```
rsk ports <host> [--json]      # listening ports with a ready-to-copy forward command
rsk ps <host>                  # jobs started with `exec --detach` (not Windows)
rsk kill <host> <job-id>       # terminate a job and its children (not Windows)
```

`rsk get` streams the archive straight into the extractor, so memory use does
not grow with the download size.

## rsk fanout

```
rsk fanout --hosts dev1,dev2 -- <cmd>     # or --all
rsk fanout --all --concurrency 8 --timeout 60s --json -- <cmd>
```

Runs one command on several configured hosts in parallel, prints a `== host
[ok|failed] rc=... ==` block per host, and exits 1 if any host failed. Each
host uses its own default session and stored authentication.

## Connection reuse (experimental)

`--broker` (or `RSK_BROKER=1`) keeps one local SSH connection per host and
multiplexes short-lived invocations over it: measured round trips drop from
~1.9s to ~0.13s. It is opt-in because rapid daemon/session restarts can still
race the multiplexer. Without the flag every invocation opens its own
connection.

## rsk down <host>

Stops the daemon. Sessions are keepers with their own processes, so they keep
running (and so do their background jobs) until you ask for them to stop.

```
--session NAME    stop just that session, leave the daemon running
--kill-sessions   stop every session as well
--force           kill running commands immediately (default waits up to 30s)
--purge           stop sessions and delete ~/.rsk (bin, run, state) and the host entry
```

`--kill-sessions` also forgets the environment snapshot of those sessions, so a
later command starts clean. A session that died by accident (daemon crash,
keeper killed) keeps its snapshot and is recreated with the same variables.

## rsk up <host> --inline

Keeps sessions inside the daemon again (they end when it stops). Useful on hosts
where detached processes are restricted. To switch back to per-session keepers,
run `rsk up <host> --restart` without `--inline`.

## rsk hosts / rsk doctor / rsk version

* `rsk hosts` lists known hosts with platform, daemon version and last seen.
* `rsk doctor <host>` runs ssh, upload, daemon and exec checks with timings.
* `rsk version` prints client version and protocol API version.
* `rsk version --check` performs a foreground GitHub Release check.
* `RSK_NO_UPDATE_CHECK=1` disables the automatic once-per-day notice.

## rsk upgrade

Explicitly downloads the latest stable client matching the current OS and
architecture. It verifies the detached `SHA256SUMS.txt.sig` with the embedded
Ed25519 public key, checks the client SHA-256, executes the downloaded binary's
`version` command, then installs it atomically. The previous client is retained
as `rsk.old` or `rsk.exe.old`.

```
--dry-run          select and report the asset/checksum without installing
--force            reinstall when the local and latest versions match
--json             structured result
```

On Windows the verified replacement is completed by a hidden helper after the
current process exits. Its log is placed beside `rsk.exe`. Automatic update
checks never install anything; only this command changes the local client.

## rsk login / rsk logout

```
rsk login <host> [--password-stdin]   # store a DPAPI-encrypted password, verify it, pin the host key
rsk logout <host>                     # forget it
```

Password-only hosts (no keys, no sudo) work through PuTTY's `plink`/`pscp`
(must be installed) on Windows clients: `rsk` selects plink automatically once
a password is stored. Saved passwords are currently Windows-only.
`--password-stdin` reads the password from stdin for scripted setup; otherwise
it is prompted with echo off. `--ask-pass` lets the system ssh prompt on a
terminal instead (never used automatically, so agents never hang on a hidden
prompt). `--ssh-impl ssh|plink` forces a transport.
