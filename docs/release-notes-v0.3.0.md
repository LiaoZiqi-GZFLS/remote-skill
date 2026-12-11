# rsk v0.3.0

This is the first release with bounded session lifetime and signed self-updates.

## Highlights

- Sessions idle for 24 hours are hibernated automatically. Reusing the same name
  restores the working directory, environment, history and recent scrollback.
- Each host defaults to a hard limit of 64 sessions. The limit is concurrency-safe
  and returns a clear `conflict` error instead of silently killing sessions.
- New `rsk prune <host> --older-than 24h --dry-run` previews abandoned sessions;
  omitting `--dry-run` explicitly stops and forgets matching sessions.
- `rsk up` accepts `--idle-timeout` and `--max-sessions`; `0` disables either guard.
- `rsk version --check` and an at-most-daily background check report newer stable
  releases without blocking normal commands.
- `rsk upgrade` verifies an Ed25519-signed `SHA256SUMS.txt`, verifies the downloaded
  client SHA-256 and version, then replaces the binary atomically.
- Linux, macOS and Windows builds now include native `amd64`/`arm64` client assets.

## Behavior changes

- The default session idle timeout is now 24 hours.
- The default maximum is now 64 sessions per host.
- `rsk down` still keeps sessions running; use `--kill-sessions` or `rsk prune`
  for explicit removal.
- Automatic update checks only notify. They never download or install implicitly.
- Explicit `prune` and `down --session` forget session state; automatic idle
  hibernation preserves the snapshot.

## Upgrade notes

- `v0.2.0` does not include `rsk upgrade`. Install `v0.3.0` manually once, then
  future releases can use `rsk upgrade`.
- Set `RSK_NO_UPDATE_CHECK=1` to disable automatic update notices.
- Windows ARM64 is cross-built and covered by compile checks. Native Windows ARM64
  end-to-end testing is still pending, so treat that platform as experimental.
- Release assets are signed; verify `SHA256SUMS.txt.sig` with the embedded public key
  if downloading manually.
