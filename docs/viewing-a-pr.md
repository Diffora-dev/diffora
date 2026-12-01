# Viewing a pull request

There are three ways to open a pull request as a Diffora review. All of them build the same page.

| Command | Use it when |
| --- | --- |
| `diffora map` | You have a branch checked out locally and want a review of it against its base |
| `diffora view` | You have a GitHub PR number or link and a clone of the repository |
| `diffora serve` | You want to paste links into a web page, or swap `github.com` for the Diffora address |

## `diffora map`: a local branch

```sh
diffora map -base origin/main                    # writes diffora-map.html
diffora map -base origin/main -out pr.html -open
```

`map` lists the files changed between `-base` and `-head` (default `HEAD`) using `git diff base...head`, so only the PR's own changes count. It matches each file to its station and writes one self-contained HTML file. The file needs no network and loads no fonts or scripts from elsewhere, so you can open it, attach it to a PR, or send it to a reviewer.

If no files changed, nothing is written and the exit code is 0. The station file is read from `-head`; if it is not committed yet, the copy on disk is used and a note says so.

## `diffora view`: a GitHub PR

```sh
diffora view 123 -open          # or a PR URL; needs the GitHub CLI (gh)
diffora view 123 -edit          # the same page, served on 127.0.0.1 so you can edit the map
```

`view` fetches the PR's two ends into refs of their own, then builds the page. You do not need to run `init` or `map` first: if the repository has no station file, `view` runs `diffora init` on the latest commit and stops with a message if that fails.

It builds the map and the call graph for the PR's head, and reuses a saved result when the commits and station file have not changed. Pass `-rescan` to force a fresh scan.

## `diffora serve`: the web page

```sh
diffora serve                      # http://127.0.0.1:8080
diffora serve -addr 127.0.0.1:9000 -cache ~/.diffora/serve -no-stories
```

The home page has a box for a GitHub pull request link. A PR also has an address of its own: replace `github.com` with the server's host and keep the path (`/owner/repo/pull/123`).

- **Public repositories only.** The server asks GitHub, through your `gh` login, whether the repository is public and the PR exists. A private repository gets the same "could not find" page as a missing one, so it never confirms that a private repository exists.
- **The first visit** shows an opening state while the server clones the repository into its cache (once), builds the page, and reloads into the review. The page is kept in the cache. Add `?refresh=1` to the address to build it again.
- **Local only by default.** The server listens on `127.0.0.1`, because opening a PR uses your `gh` login and your LLM backend.
- **Other GitHub tabs.** `/files` and `/commits/<sha>` open the same page. Other tabs, such as `/checks`, redirect to the PR.
- **Logs.** The server writes one line per request and per step of a build to the terminal and to `<cache>/logs/serve-YYYY-MM-DD.log` (mode 0600, a new file each day, never deleted for you). Use `-v` to see every line a build prints, `-log-dir` to move the folder and `-no-log` to keep logs on the terminal only. The log names the repositories and PRs people opened, so treat it like the cache.

## Giving unowned files an owner

The Unowned zone lists changed files that no station owns. When the page is served (`view -edit`, or `serve`), you can fix that without leaving the page:

1. Drag an unowned file, or the whole Unowned tile, onto a station or onto a zone's empty ground. You can also right-click it, or use **Give an owner…** in the panel.
2. In the dialog, choose **what** to assign (the files, their folders, or a pattern) and **where** (a station, or a new station in a zone or in a new zone). Folders are the default only when no station already has files in them.
3. Review the exact change to `.diffora/stations.yaml` that the dialog shows, then save.

Saving edits the station file in place, so comments and columns stay. Nothing is written unless the result passes `diffora check`. The page is rebuilt without calling an LLM and reloaded, and **Undo** is available.

Nothing is committed or pushed. If git does not track the station file, the change stays on your machine. If it does, the change is left in your working tree for you to commit. A PR that ships its own station file is not edited this way.

## Editing the review and the diagram

When the page comes from `serve`, the panel has an **Edit** button:

- **Description** edits the summary, key changes, risks, decisions, recommendation and the route. Saving writes `.diffora/reviews/<sha>.yaml` in the clone and rebuilds the page from it.
- **Diagram** renames stations, moves them to another zone, adds, removes or relabels lines, and moves a file's claim to another station. Saving changes `.diffora/stations.yaml` in place. The first version is kept as `stations.yaml.orig`.

A file claimed through a folder pattern (`src/**`) cannot be moved, because the station file has no way to leave one file out of a pattern. Edits land in the server's clone and are not pushed anywhere: copy the files into your branch to share them. Writes are accepted only from the page the process itself served.
