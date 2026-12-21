#!/usr/bin/env bash
set -euo pipefail

IP_BIN="${IP_BIN:-$(command -v ip || true)}"
if [[ -z "$IP_BIN" || ! -x "$IP_BIN" ]]; then
  echo "iproute2 is required for this smoke test" >&2
  exit 1
fi

version="$($IP_BIN -Version 2>&1 || true)"
if ! grep -Eqi 'iproute2-[0-9]+(\.[0-9]+)+' <<<"$version"; then
  printf 'could not identify iproute2 version from: %s\n' "$version" >&2
  exit 1
fi
printf 'Detected %s\n' "$version"

# `ip link help` is a read-only parser/help probe; this never creates a device
# and does not require CAP_NET_ADMIN. Output differs across iproute2 releases,
# so only an explicit unknown-type error is considered a definitive failure.
for kind in ipip sit ip6gre erspan bareudp; do
  output="$("$IP_BIN" link help "$kind" 2>&1 || true)"
  if grep -Eqi 'unknown (device )?type|not supported' <<<"$output"; then
    printf 'iproute2 does not recognise tunnel type %s\n%s\n' "$kind" "$output" >&2
    exit 1
  fi
  printf 'iproute2 help probe completed for %s\n' "$kind"
done
