#!/usr/bin/env bash
# Read-only: is this run worth driving? Prints one line per check, exits 1 if any check fails.
# Usage: doctor.sh [run-dir]   (a run dir from launch.sh, or DV_RUN, DV_BIN, DV_FX set)
if [[ -n ${1:-} ]]; then . "$1/env"; fi
REPO=$(cd "$(dirname "$0")/../../../.." && pwd)
fail=0; ok() { echo "ok    $*"; }; bad() { echo "FAIL  $*"; fail=1; }
[[ -n ${DV_RUN:-} && -d $DV_RUN ]] && ok "run dir $DV_RUN" || bad "DV_RUN unset or missing: eval \"\$(launch.sh)\""
[[ -x ${DV_BIN:-} ]] && ok "binary $DV_BIN" || bad "binary missing: rerun launch.sh"
built=$(cat "$DV_RUN/bin/BUILT_FROM" 2>/dev/null); head=$(git -C "$REPO" rev-parse HEAD)
[[ $built == "$head" ]] && ok "binary built from HEAD $head" || bad "binary built from ${built:-?}, checkout is at $head: rerun launch.sh"
newer=$(find "$REPO/cmd" "$REPO/web/page" "$REPO/internal" "$REPO/docs" -name '*.go' -newer "$DV_BIN" 2>/dev/null | head -3)
[[ -z $newer ]] && ok "no Go file changed since the build" || bad "Go files changed since the build (e.g. $newer): rerun launch.sh"
if [[ -n $(git -C "$REPO" status --porcelain -- web/src) && -z $(git -C "$REPO" status --porcelain -- web/page/template.html) ]]; then
  bad "web/src has uncommitted changes but web/page/template.html does not: run 'npm run build' in web/, then launch.sh"
else ok "embedded page template is not behind web/src"; fi
if [[ -d ${DV_FX:-} ]]; then
  [[ $(git -C "$DV_FX" branch --format='%(refname:short)' | sort | tr '\n' ' ') == "main pr " ]] && ok "fixture has main and pr" || bad "fixture branches wrong: rerun launch.sh"
  "$DV_BIN" check -C "$DV_FX" -sha main >/dev/null 2>&1 && ok "station file passes check at main" || bad "fixture station file fails check at main"
else bad "fixture missing: rerun launch.sh"; fi
NM=${DV_NODE_MODULES:-$HOME/.cache/diffora-verify/node/node_modules}
[[ -d $NM/playwright ]] && ok "playwright in $NM" || bad "playwright missing: (mkdir -p ~/.cache/diffora-verify/node && cd \$_ && npm init -y && npm i playwright)"
[[ -d "/Applications/Google Chrome.app" || -n ${DV_CHROME_CHANNEL:-} ]] && ok "Chrome for page.mjs" || bad "no Google Chrome: set DV_CHROME_CHANNEL=chromium after 'npx playwright install chromium'"
if [[ -f ${DV_RUN:-/nonexistent}/serve.pid ]]; then
  pid=$(cat "$DV_RUN/serve.pid"); url=$(cat "$DV_RUN/serve.url")
  if kill -0 "$pid" 2>/dev/null && [[ $(ps -o command= -p "$pid") == "$DV_BIN serve"* ]]; then
    [[ $(curl -s -o /dev/null -w '%{http_code}' "$url/") == 200 ]] && ok "serve pid $pid answers at $url" || bad "serve pid $pid is up but $url/ does not answer 200"
  else bad "serve.pid $pid is not our diffora serve: rm $DV_RUN/serve.pid and rerun serve-up.sh"; fi
fi
exit $fail
