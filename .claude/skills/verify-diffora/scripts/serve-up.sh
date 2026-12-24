#!/usr/bin/env bash
# Start `diffora serve` for this run on a free 127.0.0.1 port, with its cache and logs inside the run.
# Usage: serve-up.sh [run-dir]  (a run dir from launch.sh, or DV_RUN and DV_BIN set)
# Prints: export DV_URL=http://127.0.0.1:<port>   Waits until / answers 200. Never touches ~/.diffora.
set -euo pipefail
if [[ -n ${1:-} ]]; then . "$1/env"; fi
: "${DV_RUN:?run launch.sh first}" "${DV_BIN:?run launch.sh first}"
if [[ -f "$DV_RUN/serve.pid" ]] && kill -0 "$(cat "$DV_RUN/serve.pid")" 2>/dev/null; then
  echo "export DV_URL=$(cat "$DV_RUN/serve.url")"; exit 0
fi
PORT=$(python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1",0)); print(s.getsockname()[1])')
URL="http://127.0.0.1:$PORT"
mkdir -p "$DV_RUN/work/serve-cache"
"$DV_BIN" serve -addr "127.0.0.1:$PORT" -cache "$DV_RUN/work/serve-cache" -log-dir "$DV_EVIDENCE/serve-logs" -no-stories \
  > "$DV_EVIDENCE/serve.stdout" 2>&1 &
echo $! > "$DV_RUN/serve.pid"; echo "$URL" > "$DV_RUN/serve.url"
for _ in $(seq 1 50); do
  if [[ $(curl -s -o /dev/null -w '%{http_code}' "$URL/") == 200 ]]; then
    echo "serve-up: ready at $URL (pid $(cat "$DV_RUN/serve.pid"))" >&2; echo "export DV_URL=$URL"; exit 0
  fi
  kill -0 "$(cat "$DV_RUN/serve.pid")" 2>/dev/null || { echo "serve-up: serve exited; see $DV_EVIDENCE/serve.stdout" >&2; exit 1; }
  sleep 0.2
done
echo "serve-up: no 200 from $URL/ after 10s; see $DV_EVIDENCE/serve.stdout" >&2; exit 1
