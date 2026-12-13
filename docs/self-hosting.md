# Self-hosting

Run Diffora in Docker on your own machine, for yourself, and review PRs in your private repositories. You need Docker and `git`. You don't need Go, `gh` or Claude Code on the machine.

```
browser ──127.0.0.1:8080──▶ [container: diffora serve -private]
                               ├─ gh (GH_TOKEN) ──▶ github.com
                               ├─ API key or Claude Code ──▶ Anthropic
                               └─ /cache (volume diffora-cache)
```

## Start it

From a clone of this repository:

```sh
git clone https://github.com/Diffora-dev/diffora.git && cd diffora
GH_TOKEN=$(gh auth token) ANTHROPIC_API_KEY=sk-ant-… docker compose up
```

With a Claude subscription instead of an API key, pass `CLAUDE_CODE_OAUTH_TOKEN` in place of `ANTHROPIC_API_KEY`. See [Credentials](#credentials).

Open `http://localhost:8080`, paste a PR link, public or private, and you get the page [`diffora serve`](/docs/viewing-a-pr#diffora-serve-the-web-page) gives: review, route, map, comments, chat and map editing. The first start pulls the image `ghcr.io/diffora-dev/diffora:latest`. To build it from your checkout instead, run `docker compose up --build`.

Clones, built pages and logs are kept in the Docker volume `diffora-cache`, so a restart does not clone again or call the LLM again. Add `?refresh=1` to a PR address to build it again.

## Credentials

All are environment variables. Set `GH_TOKEN` and one of the other two. `docker compose up` stops if `GH_TOKEN` is missing.

| Variable | What it is for |
|---|---|
| `GH_TOKEN` | A GitHub token. Diffora reads PRs, clones and comments as this login. `gh auth token` prints the one you already have; or make a token that can read your repositories |
| `ANTHROPIC_API_KEY` | An Anthropic API key, for the review, the route, the station file draft and the chat |
| `CLAUDE_CODE_OAUTH_TOKEN` | Instead of an API key: a token for your paid Claude plan. The image runs Claude Code with it |

To get the subscription token, run this once on a machine with Claude Code and a browser:

```sh
claude setup-token
```

It prints a token that lasts a year. Copy it and start the container with `CLAUDE_CODE_OAUTH_TOKEN=<token>`. If both are set, the API key wins. With neither, reviews fail with Claude Code's `Not logged in`.

## Don't expose this port

The container answers anyone who reaches port 8080 with your GitHub login and your API key, and can open every private repository the token can read. `docker-compose.yml` publishes the port on `127.0.0.1` only, so only your machine reaches it, and the server answers only requests addressed to `localhost` or `127.0.0.1`. Keep it that way: don't change the port line to `8080:8080` or `0.0.0.0`, and don't put it behind a proxy for other people.

Keep `8080` on both sides of the port line. The server checks that the port in the address matches its own.

## Map edits stay in the container

Fixing unowned files from the page edits `.diffora/stations.yaml` in the container's clone, not in your branch. To keep an edit, copy the file out and commit it:

```sh
docker compose cp diffora:/cache/repos/<owner>/<repo>/.diffora/stations.yaml .diffora/stations.yaml
```

Owner and repository are lower case in that path.

## Share a review

Shared links are not supported yet. To show a review to someone, save the page in your browser and send them the file. In Chrome choose **Webpage, HTML only**, in Safari **Page Source**. The page holds everything it shows, so it opens from the file with no server and no network.

A saved page has the review, the route, the map and the diff. It has no GitHub comments, no chat, no map editing and no code view of files outside the PR, since those need the server.

**A saved page contains your code.** The diff and the review of a private repository are in the file. Send it only to people who may read that code.
