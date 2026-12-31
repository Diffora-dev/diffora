# Station File Spec

Draft v0 · 2026-11-22

The station file describes a system in the smallest form that can draw a map: the **stations** (parts of the system, each owning some files) and the **edges** (who hands work to whom). A developer owns it. An LLM may draft the first version (`diffora init`). Diffora changes it only when you ask it to, from the map page (`diffora view -edit`), editing it in place so comments and columns stay.

## Design rules

1. **Plain YAML.** Any editor, linter and diff tool works.
2. **Strict.** Unknown keys, duplicate ids and unresolved names are errors. A typo never silently becomes a new station.
3. **Language-neutral.** Nothing in the file names a language. `diffora check` never reads code.
4. **The file claims; `check` doesn't prove.** Edges are drawn because the file says so. `diffora verify` checks them against code.
5. **One owner per file.** No precedence order, because order is a hidden rule people forget.

## Location

`.diffora/stations.yaml` at the repo root. It is reviewed like code.

## File shape

Top-level keys. Anything else is an error.

| Key | Required | Meaning |
| --- | --- | --- |
| `stations` | yes | The parts of the system |
| `edges` | yes | Lines between stations (may be empty) |
| `hide` | no | Globs for files that are not drawn |
| `tests` | no | Globs for files that count as tests, added to the built-in name rules |
| `not_tests` | no | Globs for files that are never tests; wins over `tests` and the built-in rules |

```yaml
stations:
  - {id: checkout, name: Checkout, group: Shop,     files: ["src/checkout/**"]}
  - {id: payments, name: Payments, group: Shop,     files: ["src/payments/**"]}
  - {id: emails,   name: Emails,   group: Shop,     files: ["src/emails/**"]}
  - {id: stripe,   name: Stripe,   group: External}   # no files = outside the repo

edges:
  - {from: checkout, to: payments, label: charges card}
  - {from: payments, to: stripe,   label: creates charge}
  - {from: checkout, to: emails,   label: sends receipt}

hide: [".github/**", "docs/**"]             # not part of the system
```

## Stations

| Field | Required | Rule |
| --- | --- | --- |
| `id` | yes | Slug `[a-z0-9][a-z0-9-]*`, up to 40 characters. Unique |
| `name` | yes | What the map shows. Up to 28 characters |
| `group` | no | Zone name, up to 28 characters. Stations with the same group are drawn together in one colored zone. Zones run left to right in order of first appearance in the file. Case counts, so spell each group the same everywhere |
| `packages` | no | Package names as the code imports them: npm (`pg`), Go import paths (`database/sql`), Python modules (`boto3`) or Java packages (`com.stripe`); in Python and Java, "under" means after a `.`. On an outside station (no `files`) they stand for that service, for example `[pg, drizzle-orm/node-postgres]`: `diffora verify` matches them against the code's imports to confirm a line to that station. A name matches itself and anything under it (`pg` matches `pg/lib/x`). Without `packages`, an outside station is matched by name: its id must appear as a whole word in the package name (`sqs` in `@aws-sdk/client-sqs`), and the result says so. On a station with `files` they are libraries the station is built on (`winston` for logging, `react-email` for notifications): no line is drawn, and the packages stop appearing in the list of outside packages nobody claims |
| `files` | no | A list of globs. A station with `files` is inside the repo. A station without `files` is outside it (an external service, a database) |
| `rules` | no | A list of rules for `diffora review`. Each is `{id, callers, mode}` or `{id, must, mode}`: `id` is a slug unique among all rules, `callers` lists the station ids that may call this station (`[]` for none), `must` says in plain words what must hold (judged by a model), and `mode` is `report` (the default) or `block` |

Nothing else.

## Globs

- Matched against repo-relative paths from `git ls-tree -r --name-only <sha>`, with forward slashes.
- `*` matches within one folder level. `**` matches any depth.
- A leading `/` is not allowed.
- Matching is case-sensitive.
- `**` must be a whole path segment (`src/**`, not `src/a**`), and a glob cannot end in `/`. To match a folder, write `src/payments/**`.
- There is no negation and no "most specific glob wins". When one station's folder sits inside another's, the outer glob must stop short of it. For example, if `search` owns `src/app/search/**`, then `app` owns `src/app/*` and `src/app/api/**`, not `src/app/**`, or the two double-claim the search files.

## Edges

Each edge is a YAML object, written in the same one-line style as stations.

| Field | Required | Rule |
| --- | --- | --- |
| `from` | yes | A station id |
| `to` | yes | A station id |
| `label` | no | What the edge does, in a few words ("charges card"). Up to 30 characters, not empty. It is optional, but the map reads much better with one |
| `prov` | no | Where the line's claim comes from: `code` (proven by the scanner), `asserted` (a person says so, for links the code can't show, such as plain HTTP between two apps) or `inferred` (an LLM guessed). Leave it out to have the line checked against the code. `diffora verify` draws an `asserted` line dashed and never flags it as wrong, and tells you when the code starts to back it so the mark can go |

- The arrow points the way work moves: a call, a send, a write. A caller points at the station it calls.
- `from` and `to` must both exist, and must differ. An edge from a station to itself is an error.
- No other fields.
- One edge per `from`/`to` pair. The same pair written twice with the same label is a warning (it is merged). With different labels it is an error: combine them into one label.
- The map draws the label on the line. The LLM draft writes a label for every edge it proposes.

## Coverage: who owns each file

Every file in the repo at a commit is checked against the globs of all stations and `hide`.

| Matches | Result |
| --- | --- |
| Exactly one station | Owned by that station |
| `hide` only | Not drawn, ignored in PRs |
| More than one station, or a station and `hide` | **Error:** `double-claimed-file` |
| Nothing | **Warning:** `unowned-file` |

On a PR, a changed file that matches nothing is shown on the map as **Unowned**, with a count. The map is still drawn. Unowned files are warnings, not errors, because a PR can add a folder before the station file catches up. Noise such as CI config or docs belongs in `hide`.

## Comments

Station files use YAML syntax. Quote globs beginning with `*`, such as `"**/*.go"`, because YAML treats an unquoted leading asterisk as an alias. Aliases and multiple documents are not supported. YAML block scalars are accepted as text.

YAML `#` comments are allowed. A guess by the LLM draft is marked `# TODO(confirm): <question>` on the line above. The checker reports how many `TODO(confirm)` marks remain, so a developer knows what is still unchecked.

## Parsing steps

Each step adds to one problem list and keeps going, so a run shows everything that is wrong.

1. **Load** the YAML strictly. Unknown or duplicate keys are errors.
2. **Check shape:** required fields, slug format, length limits.
3. **Build the id table.** Duplicate ids are errors.
4. **Check edges.** Resolve `from` and `to` against the id table, and report unresolved names, self-loops, bad labels and repeated pairs.
5. **List files** with `git ls-tree -r --name-only <sha>`.
6. **Match files** to stations and `hide`. Report double-claimed and unowned files, and stations whose globs match nothing.
7. **Emit** the stations, edges and problems for the map step.

## Problems

| Code | Level | Meaning |
| --- | --- | --- |
| `bad-yaml` | error | Invalid YAML, unsupported aliases, or multiple documents |
| `duplicate-key` | error | A key appears twice in the same mapping |
| `bad-shape` | error | A value has the wrong type, such as a station that is not a mapping, or an empty `files` list |
| `missing-field` | error | A required key is missing (`stations`, `edges`, or a station's `id` or `name`) |
| `unknown-key` | error | A key that is not in this spec |
| `bad-name` | error | Station name longer than 28 characters |
| `bad-group` | error | A `group` that is empty or longer than 28 characters |
| `similar-group` | warning | Two group names that differ only by case or spacing, which would be drawn as two zones |
| `reserved-group` | warning | A `group` named `Unowned` (case-insensitive), which collides with the reserved area name for unowned files |
| `bad-packages` | error | A `packages` entry that is empty or has spaces |
| `bad-glob` | error | A glob that is empty, starts or ends with `/`, or uses `**` inside a segment |
| `bad-slug` | error | Station id not in the allowed format |
| `duplicate-id` | error | Two stations, or two rules, share an id |
| `unresolved-ref` | error | An edge or a rule names a station that does not exist |
| `self-loop` | error | An edge from a station to itself |
| `bad-edge` | error | An edge missing `from` or `to`, or with an empty or too-long label |
| `bad-prov` | error | A `prov` that is not `code`, `asserted` or `inferred` |
| `bad-rule` | error | A rule `mode` that is not `report` or `block`, an empty `must`, or a rule with both `must` and `callers` |
| `double-claimed-file` | error | A file matches more than one station, or a station and `hide` |
| `empty-station` | error | A station's globs match no files |
| `unowned-file` | warning | A file matches no station and no `hide` |
| `duplicate-edge` | warning | The same `from`/`to` pair appears twice with the same label |
| `conflicting-edge` | error | The same `from`/`to` pair appears twice with different labels |
| `orphan-station` | warning | A station appears in no edge |

## Not in this spec

- Flows and their colors
- Descriptions such as `does`, and the `tech` tag
- Several edges between the same two stations
- Layout. It is generated each time

## Decisions

1. **One edge per pair of stations, with one combined label** (decided 2026-11-22). If `payments` both charges and refunds Stripe, the label says so ("charges and refunds"). Several labeled edges between the same pair can be reconsidered if the combined labels turn out too crowded.
2. **No exclude list on stations** (decided 2026-11-22). A list of files a station does not own would grow too large. Ownership is set by the globs alone, plus `hide`.
