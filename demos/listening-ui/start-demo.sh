#!/usr/bin/env bash
set -euo pipefail
demo_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
demo_port="${1:-5174}"
if [[ ! "$demo_port" =~ ^[0-9]+$ || ${#demo_port} -gt 5 ]] || (( 10#$demo_port < 1024 || 10#$demo_port > 65535 )); then
  printf 'Choose a port from 1024 to 65535.\n' >&2
  exit 1
fi
demo_port="$((10#$demo_port))"
printf 'Maloja design demo: http://127.0.0.1:%s\nPress Ctrl+C to stop.\n' "$demo_port"
exec python3 -m http.server "$demo_port" --bind 127.0.0.1 --directory "$demo_dir"
