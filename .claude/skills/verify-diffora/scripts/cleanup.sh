#!/usr/bin/env bash
# Stop what this run started and delete its scratch state. Keeps $DV_RUN/evidence.
# Usage: cleanup.sh [run-dir]   (a run dir from launch.sh, or DV_RUN set)
set -uo pipefail
if [[ -n ${1:-} ]]; then . "$1/env"; fi
: "${DV_RUN:?nothing to clean: DV_RUN unset}"
if [[ -f $DV_RUN/serve.pid ]]; then
  pid=$(cat "$DV_RUN/serve.pid")
  if kill -0 "$pid" 2>/dev/null && [[ $(ps -o command= -p "$pid") == *"/bin/diffora serve"* ]]; then
    kill "$pid"; for _ in $(seq 1 25); do kill -0 "$pid" 2>/dev/null || break; sleep 0.2; done
    kill -0 "$pid" 2>/dev/null && kill -9 "$pid"
  fi
  rm -f "$DV_RUN/serve.pid" "$DV_RUN/serve.url"
fi
rm -rf "$DV_RUN/work" "$DV_RUN/bin"
echo "cleanup: stopped this run's server, removed $DV_RUN/work and bin. Evidence kept in $DV_RUN/evidence:"
ls "$DV_RUN/evidence"
