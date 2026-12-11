# Map page

`diffora map` writes one self-contained HTML page for a PR: a reading route in the sidebar, a metro-style map that lights up touched stations and lines, an always-red Unowned zone, a Classic Diff tab, and Before/After views. It loads nothing from the network.

## Sub-features

- `map-write` writes the HTML file and reports `N files changed, M stations touched`; writes nothing when no files changed.
- `map-route` shows the route stops in the sidebar and steps through them with `Next →` / `← Back`.
- `map-zones` draws zones with stations and changed files, marks edited (`~`) and new (`+`) files, and the dashed red `UNOWNED` zone.
- `map-classic` shows the diff under the `Classic Diff` tab.
- `map-views` switches `Changed` / `Full architecture`, `Before` / `After`, `Flow`, and the levels `Repo`, `Zone`, `File`, `Code`, `Network`.
- `map-offline` has no console errors and no failed network requests when opened from `file://`.

## How to get to it (user POV)

- `diffora map -base <rev> [-head <rev>] -out <file.html>`, then open the file (`-open` opens it in the default browser).
- The same page comes from `diffora view` and from `diffora serve` (see github-pr.md), with server-only features added.

## Driving it with page.mjs

Preconditions:

- Baseline from the README; `DV_NODE_MODULES` exported.

- **Write the page.** Run `$DV_BIN map -C "$DV_FX" -base main -head pr -no-stories -out "$DV_EVIDENCE/map.html"`. Exit 0; stderr/stdout `wrote .../map.html (3 files changed, 1 stations touched)`; `ls -l "$DV_EVIDENCE/map.html"` shows ~200 KB.
- **Landing view and zones.** Run `node $S/page.mjs "$DV_EVIDENCE/map.html" "$DV_EVIDENCE/map-zones" text:SHOP text:UNOWNED "text:payments/charge.py" "text:refunds/policy.py"`. Exit 0. `map-zones-0.png` shows the sidebar header `3 files changed in 1 station`, the Shop zone with Checkout → Payments, `~ payments/charge.py` and `+ payments/refund.py`, and the red dashed `UNOWNED` zone with `+ refunds/policy.py`.
- **Route.** Run `node $S/page.mjs "$DV_EVIDENCE/map.html" "$DV_EVIDENCE/map-route" "click:Next" "text:Stop 2 of 5" "click:Back" "text:Stop 1 of 5"`. Exit 0; `map-route-1.png` has the second stop (`Lines this change crosses`) selected.
- **Classic Diff.** Run `node $S/page.mjs "$DV_EVIDENCE/map.html" "$DV_EVIDENCE/map-classic" "click:Classic Diff" text:charge_card "click:Map"`. Exit 0; `map-classic-1.png` shows the diff of `src/payments/charge.py`.
- **Views.** Run `node $S/page.mjs "$DV_EVIDENCE/map.html" "$DV_EVIDENCE/map-views" "click:Full architecture" "click:Before" "click:After" "click:Changed" "click:Zone" "click:Repo"`. Exit 0; each PNG differs from the previous one in the way the button says.
- **Proof.** Read the PNGs named above and the JSONs (`consoleErrors`, `pageErrors`, `failedRequests` all empty).

## Gotchas

- Forgetting `-no-stories` makes `map` call the Claude CLI or API for the route (~15 s, uses the user's login, different text each run) and writes `.diffora/reviews/<sha>.yaml` into the fixture. With `-no-stories` the route is one stop per station plus the fixed stops, so there are 5.
- The page is built from `web/page/template.html`, embedded at build time. A change to `web/src` shows only after `npm run build` in `web/` and `launch.sh`.
- `Next` and `Back` are matched by accessible name; the visible labels carry arrows (`Next →`, `← Back`).
- With no changed files `map` writes no file and exits 0; a missing HTML file is then correct, not a failure.
