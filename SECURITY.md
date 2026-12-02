# Security policy

## Reporting a problem

**Please report privately. Do not open a public issue, pull request or
discussion.**

Use GitHub's private vulnerability reporting:
[**Report a vulnerability**](https://github.com/Diffora-dev/diffora/security/advisories/new)
(or the repository's **Security** tab). Only you and the maintainers can see the
report.

Include what you can: the version or commit, the command and flags you ran, steps
to reproduce, and what an attacker gains. A small proof of concept helps. Test
only against repositories and accounts you own, and leave real tokens and private
data out of the report.

We aim to acknowledge a report within a week, then tell you whether we can
reproduce it and how we plan to fix it. Please give us time to release a fix
before you publish details. We are happy to credit you in the advisory.

## Supported versions

Diffora is before 1.0. Fixes go into `main` and the next release; older releases
are not patched.

## Why this matters here

Diffora runs on your machine with your credentials, and it reads content written
by other people.

- **`diffora serve` and `diffora view -edit` act as your `gh` login.** From the
  page they serve you can read a pull request's comments and post comments and
  reviews, including approvals, in your name.
- **They render other people's content in that page**, including GitHub comment
  markdown and the HTML inside it. Script running in the page could do anything
  the page can.
- **They use your LLM backend**, and send it repository content such as file
  names, source and diffs.
- **`init` runs on repositories you may not have written.** `serve` and `view`
  run it when a repository has no station file, and with the CLI backends an
  agent works inside that repository.

## What counts as a vulnerability

These are the boundaries Diffora is meant to hold. A way past any of them is a
vulnerability, and so is anything else with a similar effect:

- Comment text, file contents, paths, pull request titles or station files
  causing script to run in a page, or making it send data somewhere. (Comment
  markdown is rebuilt node by node from an allowlist in `web/src/markdown.ts`.
  Loading `https` images is intended.)
- Another website, or another machine, making `serve` or `view -edit` read or
  write anything through your `gh` login.
- `serve` showing anything about a private repository.
- Reading or writing files outside the repository or cache Diffora was pointed at.
- Content in a repository or pull request making Diffora or its LLM backend run
  commands, change files or leak secrets.
- API keys or tokens ending up in logs, saved pages or caches.

Not covered: bugs in `gh`, git, the `claude` or Codex CLIs or the LLM providers
themselves (report those to their owners), and an LLM simply writing a wrong
summary or review.

## Using Diffora safely

- `serve` has no accounts or passwords of its own. Keep it on the default
  `127.0.0.1` address. Do not bind it to another address, or put it behind a
  proxy or tunnel: whoever can reach it may be able to act as you.
- Stop `serve` and `view -edit` when you are not using them.
- Be careful opening pull requests from repositories you do not trust, for the
  reason under `init` above.
- Treat the cache folder, `.diffora/logs/` and saved pages as being as sensitive
  as the repository: they can contain source code.
