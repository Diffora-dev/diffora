# Overview

Diffora is a code review experience built for the era of coding agents. Agents can now put more code into a pull request than a person can read line by line. Diffora helps you understand what a PR is shipping, where it is risky, and what needs your attention, so you can decide where to spend your review time instead of reading every changed line in order.

## The problem

A diff is a flat list of files in alphabetical order. That worked when a person wrote a PR and the reviewer already knew the code. It works badly when:

- a PR touches dozens of files across parts of the system you have not looked at recently,
- you did not write the code, and neither did anyone you can ask,
- the important change is buried among mechanical ones, and
- you cannot tell from the file list which parts are connected.

Reviewers end up skimming, or approving on trust. Diffora gives the review a structure so that effort goes where it matters.

## How Diffora helps

Opening a pull request in Diffora gives you:

- **A written review.** A summary of the PR, its key changes, risks, decisions, and a recommendation, so you know what you are looking at before you read any code.
- **A route.** A suggested order to read the changes in, one stop at a time, instead of alphabetical files.
- **A map.** The repository drawn as parts (stations) and the connections between them, with the parts the PR touched marked. It shows where the change sits in the system, and what it could affect.
- **Zoom from the system to the line.** Start from the whole repository, narrow to a part, then to a file and the exact lines that changed.
- **Callers and callees.** For any file, what calls it and what it calls, traced across the repository for TypeScript, Python, Java, Go and C# (static calls and named constructors), so you can judge impact without searching.

## How it works

Diffora reads the PR and a small file in the repository, `.diffora/stations.yaml`, that names the parts of the system and the files each one owns. An LLM can draft that file for you, and you keep it up to date like any other file. From the two, Diffora works out which parts a PR changed, traces calls between them, and writes the review.

Open any public GitHub pull request by swapping `github.com` for the Diffora address in its link.

## Getting started

- [Quickstart](/docs/quickstart): install Diffora and open your first pull request.
- [Reading a review](/docs/reading-a-review): the panels, the route and the map.
- [Viewing a pull request](/docs/viewing-a-pr): the ways to open one.
- [Station file](/docs/station-file): describe your repository so Diffora can map it.
- [CLI reference](/docs/cli-reference): every command and flag.
- [Agent guide](/docs/agent-guide): how AI agents and automation should work with Diffora.

## The commands

| Command | What it does |
| --- | --- |
| `diffora view` | Opens a GitHub PR as a review |
| `diffora serve` | Runs the home page, where you paste a PR link |
| `diffora map` | Builds the review page for a local branch |
| `diffora init` | Drafts the station file for a repository with an LLM |
| `diffora check` | Validates the station file against the repository's files |
| `diffora match` | Lists a PR's changed files and the part that owns each |
| `diffora review` | Checks a PR against the rules in the station file: pass, block or ask |
| `diffora suggest` | Proposes rules for the station file to paste in |
