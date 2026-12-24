---
name: verify-diffora
description: Drive the real diffora binary and its map page the way a user does, to prove a change works. Builds diffora from this checkout, creates an offline Acme fixture repo with a PR branch, runs the CLI (check, match, map), opens the generated map page and the `diffora serve` home/docs in headless Chrome, and saves screenshots and transcripts as evidence. Use after changing cmd/, internal/, web/ or docs/, or whenever you need proof beyond `go test`.
---

# Verify diffora

diffora is a Go CLI. Its user surfaces are, in order of importance:

1. **The CLI** (`check`, `match`, `map`, `stats`, `verify`, `scan`): a short-lived process; proof is the command, stdout, stderr and exit code.
2. **The map page**: one self-contained HTML file written by `diffora map` (and by `view`, and served by `serve`). Proof is a headless-Chrome screenshot plus zero console/page errors.
3. **`diffora serve`**: a local HTTP server with a home page, `/docs`, `/llms.txt` and GitHub-style PR addresses.

Everything below runs **offline, without GitHub and without an LLM**, on a fixture repo the run creates. Paths that need GitHub or an LLM (`view`, PR pages under `serve`, comments, `init`) are listed in [features/github-pr.md](features/github-pr.md) with their preconditions; never claim them verified from the offline path.

All helpers are in `scripts/` next to this file. Run them from the diffora repo root as `.claude/skills/verify-diffora/scripts/<name>`; below, `S=.claude/skills/verify-diffora/scripts`.

## Launch

```bash
S=.claude/skills/verify-diffora/scripts
eval "$($S/launch.sh)"          # optional arg: a run dir; default $TMPDIR/diffora-verify/run-<timestamp>
```

`launch.sh` builds `diffora` from this checkout into `$DV_RUN/bin/`, records the commit it was built from, and creates the fixture repo `$DV_FX` (Acme shop, Python) with:

- branch `main`: stations `checkout`, `payments`, `emails` (zone `Shop`) and `stripe` (zone `External`, no files), three edges, `hide` for `.diffora/**`, `README.md`, `src/__init__.py`.
- branch `pr` (one commit on top): edits `src/payments/charge.py`, adds `src/payments/refund.py`, and adds `src/refunds/policy.py`, which **no station owns**.

Ready means stderr ends with `launch: ready.` and it printed four `export` lines: `DV_RUN`, `DV_BIN`, `DV_FX`, `DV_EVIDENCE`. Each run gets its own directory, so two runs never share state. The same lines are saved in `$DV_RUN/env`.

**Agents and headless workers:** each command runs in a fresh shell, so exported variables are lost, and a command with `eval`, `env VAR=…` or a `VAR=…` prefix needs approval. Instead, give `launch.sh` a run dir, then pass that dir to every other script, one plain command each: `$S/launch.sh /tmp/dv-12`, `$S/serve-up.sh /tmp/dv-12`, `$S/doctor.sh /tmp/dv-12`, `$S/cleanup.sh /tmp/dv-12`. Read the paths you need from `/tmp/dv-12/env`, and the server address from `/tmp/dv-12/serve.url`.

For the server (only when a feature needs it):

```bash
eval "$($S/serve-up.sh)"        # prints export DV_URL=http://127.0.0.1:<free port>
```

It starts `$DV_BIN serve -no-stories` on a free port with `-cache` and `-log-dir` inside the run, never `~/.diffora`, and returns once `GET /` answers 200.

## Doctor

```bash
$S/doctor.sh
```

Read-only. Run it first, and again whenever anything looks off. Every line must say `ok`; a `FAIL` line names the fix. It checks the binary was built from the current `HEAD` with no Go file changed since, the embedded page template is not behind uncommitted `web/src` changes, the fixture has `main` and `pr` and passes `check`, Playwright and Chrome are present, and (if started) the server's pid is our `diffora serve` and answers.

If you changed `web/src`, run `npm run build` in `web/` first: the binary embeds `web/page/template.html`, not `web/src`. Then rerun `launch.sh`.

## Drive

**CLI.** Run the binary against the fixture and keep the transcript:

```bash
{ echo '$ diffora match -C $DV_FX -base main -head pr'; $DV_BIN match -C "$DV_FX" -base main -head pr; echo "exit=$?"; } \
  > "$DV_EVIDENCE/match.txt" 2>&1
```

Always pass `-no-stories` to `map` (and `view`/`serve`). Without it `map` asks the Claude CLI or the API to write the review route: it spends the user's login, takes ~15 s, and makes the output non-deterministic.

**Pages.** `scripts/page.mjs` opens a URL or HTML file in headless Chrome at 1440×900, runs steps, and saves evidence:

```bash
export DV_NODE_MODULES=$HOME/.cache/diffora-verify/node/node_modules
node $S/page.mjs "$DV_EVIDENCE/map.html" "$DV_EVIDENCE/map" text:Payments "click:Classic Diff" text:charge_card
```

Steps: `click:<accessible name or visible text>` (buttons and tabs first, then text), `text:<string that must be visible>`, `press:<key>`, `wait:<ms>`. It writes `<prefix>-0.png` on load, `<prefix>-<n>.png` after each step, `<prefix>.webm` (a video of the whole run), and `<prefix>.json` with console errors, page errors, failed requests, failed steps, missing texts and every button's name. It exits 1 if any of those is non-empty, and gives up after 90 s.

Stable handles on the map page are accessible names and visible labels: the tabs `Map` and `Classic Diff`; the toolbar buttons `Changed`, `Full architecture`, `Flow`, `Before`, `After`; the levels `Repo`, `Zone`, `File`, `Code`, `Network`; `Next →` / `← Back` in the route; zone labels (`SHOP`, `UNOWNED`) and station names. Never click by coordinates.

The per-feature recipes are in [features/README.md](features/README.md). A proof covers every entry point the feature file lists, not one convenient one.

## Evidence

Everything goes to `$DV_EVIDENCE` (`$DV_RUN/evidence`), which cleanup keeps. Name files `<feature-id>-<what>`.

- CLI: a transcript with the literal command, stdout, stderr and `exit=<code>`.
- Page: the `page.mjs` PNGs and JSON. Read at least the final PNG before claiming anything; zero errors in the JSON is necessary, not sufficient.
- Side effects: when a command writes a file (`map -out`, a saved review, a station-file edit), show the file exists and its relevant content (`ls -l`, `git -C $DV_FX status --short`, `git -C $DV_FX diff`).

Proof standards: drive the real binary and the real page, never a test helper or an internal endpoint called by hand when the user path goes through the page. Capture the action and the resulting state. A change to the map page needs a screenshot from the step where the change shows, not only the landing view. If a recipe can't reach a path (no GitHub, no LLM), say so and name the precondition; do not substitute another path.

## Cleanup

```bash
$S/cleanup.sh
```

Stops the server this run started (by the pid in `$DV_RUN/serve.pid`, after confirming it is our `diffora serve`; never by process name), removes `$DV_RUN/work` and `$DV_RUN/bin`, and lists what is kept in `$DV_RUN/evidence`. Report that evidence path to the user. Run cleanup after a failed attempt too, so no server or port is left behind.

## Helpers

| Script | Does |
| --- | --- |
| `scripts/launch.sh [run-dir]` | Build the binary, create the fixture, print `export` lines |
| `scripts/doctor.sh` | Read-only health check; exit 1 on any `FAIL` |
| `scripts/serve-up.sh` | Start `diffora serve` for this run; print `export DV_URL=…` |
| `scripts/page.mjs <url-or-file> <prefix> [step…]` | Drive a page in headless Chrome; save PNGs and JSON |
| `scripts/cleanup.sh` | Stop this run's server; delete scratch; keep evidence |

One-time setup if `doctor.sh` reports Playwright missing: `mkdir -p ~/.cache/diffora-verify/node && cd ~/.cache/diffora-verify/node && npm init -y && npm i playwright`. `page.mjs` uses the installed Google Chrome (`channel: chrome`), so no browser download is needed (video needs one small one: `npx playwright install ffmpeg`); set `DV_CHROME_CHANNEL=chromium` after `npx playwright install chromium` on a machine without Chrome.
