# Serve home and docs

`diffora serve` runs a local web server: a home page where you paste a GitHub PR link, the documentation at `/docs` with `/llms.txt` and `/llms-full.txt` for agents, and PR pages at GitHub-style addresses (`/owner/repo/pull/N`).

## Sub-features

- `serve-home` serves the home page at `/` with a `Review PR` button.
- `serve-docs` serves `/docs` (redirects to the first page), `/docs/<slug>` for each page in `docs/docs.go`, `/llms.txt` and `/llms-full.txt`.
- `serve-redirect` redirects other GitHub PR tabs (`/owner/repo/pull/N/checks`) to the PR address.
- `serve-notfound` answers 404 for an address that is not a PR link.
- `serve-logs` writes one log line per request to the terminal and to `<log-dir>/serve-YYYY-MM-DD.log`.

## How to get to it (user POV)

- `diffora serve`, then open `http://127.0.0.1:8080`.
- `diffora serve -addr 127.0.0.1:<port> -cache <dir>`.
- From the docs site's links and from an agent fetching `/llms.txt`.

## Driving it with page.mjs and curl

Preconditions:

- Baseline from the README; `eval "$($S/serve-up.sh)"` has run, so `DV_URL` is set and doctor shows the server line `ok`.

- **Home.** Run `node $S/page.mjs "$DV_URL/" "$DV_EVIDENCE/serve-home"`. Exit 0; title `Diffora`; `serve-home.json` buttons include `Review PR`; `serve-home-0.png` shows the link box.
- **Docs.** Run `curl -s -o /dev/null -w '%{http_code} %{redirect_url}\n' "$DV_URL/docs"` (302 to `/docs/overview`), then `node $S/page.mjs "$DV_URL/docs/quickstart" "$DV_EVIDENCE/serve-docs" text:Quickstart`. Exit 0.
- **llms.txt.** Run `curl -s "$DV_URL/llms.txt" | head -5`. First line `# Diffora`, then a `>` summary line.
- **Redirect.** Run `curl -s -o /dev/null -w '%{http_code} %{redirect_url}\n' "$DV_URL/acme/shop/pull/1/checks"`. `302 $DV_URL/acme/shop/pull/1`.
- **Not found.** Run `curl -s -o /dev/null -w '%{http_code}\n' "$DV_URL/not/a/valid"`. `404`.
- **Logs.** Run `ls "$DV_EVIDENCE/serve-logs"` and `tail -5 "$DV_EVIDENCE/serve-logs"/serve-*.log`. One line per request above.
- **Proof.** Save the curl transcripts to `$DV_EVIDENCE/serve-<sub-feature>.txt` alongside the page.mjs output.

## Gotchas

- Do not open `$DV_URL/<owner>/<repo>/pull/<n>` without reading github-pr.md first: it asks GitHub through `gh`, clones the repo into the cache, and may call an LLM.
- A docs page exists only if it is listed in `Pages` in `docs/docs.go`; a new `.md` in `docs/` that is not listed 404s by design.
- `serve-up.sh` passes `-log-dir` into the evidence folder, so logs survive cleanup. Without it serve logs to `<cache>/logs/`.
