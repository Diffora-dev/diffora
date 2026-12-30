# Station file

The station file describes a system in the smallest form that Diffora needs to map it and place a PR's changes in it: the **stations** (parts of the system, each owning some files) and the **edges** (who hands work to whom). It lives at `.diffora/stations.yaml` in the repository root and is reviewed like code.

You own the file. An LLM can draft the first version with `diffora init`. After that, Diffora changes it only when you ask, from the review page, and it edits the file in place so your comments and columns stay.

## A complete example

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

The file is plain YAML and strict: an unknown key, a duplicate id or a name that does not resolve is an error, so a typo never silently becomes a new station.

## Top-level keys

| Key | Required | Meaning |
| --- | --- | --- |
| `stations` | yes | The parts of the system |
| `edges` | yes | Lines between stations (may be empty) |
| `hide` | no | Globs for files that are not drawn |
| `tests` | no | Globs for files that count as tests, on top of the built-in name rules (`*_test.go`, `*.test.ts`, `tests/` and the like). Tests draw no lines on the map and are marked as tests in a PR |
| `not_tests` | no | Globs for files that are never tests, even when a built-in rule or `tests` matches. Example: `["e2e/**"]` when `e2e/` holds product code |

## Stations

| Field | Required | Rule |
| --- | --- | --- |
| `id` | yes | A slug: `[a-z0-9][a-z0-9-]*`, up to 40 characters, unique |
| `name` | yes | What the map shows, up to 28 characters |
| `group` | no | The zone name, up to 28 characters. Stations with the same group are drawn together. Zones run left to right in order of first appearance. Spelling and case must match everywhere |
| `files` | no | A list of globs. A station with `files` is inside the repo. A station without `files` is outside it, such as an external service or a database |
| `packages` | no | Package names. On an outside station they identify that service, so `diffora verify` can confirm a line to it from the code's imports. On a station with `files` they are libraries the station is built on |
| `rules` | no | Things [`diffora review`](/docs/cli-reference#diffora-review) checks on every pull request. See [Rules](#rules) |

## Rules

[`diffora suggest`](/docs/cli-reference#diffora-suggest) proposes some to start from. A rule says what must hold for a station. There are two kinds. One says which stations may call it, and is checked by code (`callers`). The other says it in plain words, and is judged by a model (`must`):

```yaml
  - id: payments
    name: Payments
    files: ["src/payments/**"]
    rules:
      - {id: only-checkout, callers: [checkout]}                          # who may call; reports
      - {id: idempotency, must: "every charge has an idempotency key", mode: block}   # plain words
```

| Field | Required | Rule |
| --- | --- | --- |
| `id` | yes | A slug like a station id, unique among all rules in the file |
| `callers` | one of the two | Ids of the stations that may call this one. `[]` means no other station may. A station may always call itself |
| `must` | one of the two | One sentence saying what must hold. Put it in double quotes if it has a comma or a colon. It must fit on one line |
| `mode` | no | `report` (the default) or `block`. A rule on `report` is listed but never holds a pull request, not even with a question |

For `callers` rules:

- A call from a file that no station owns, hidden files included, breaks the rule. Test files do not count, unless code that is not a test imports them. Stories and the config files of vitest, jest, playwright and cypress do not make a test count, but a call in one of those files does.
- An import counts as a call even when nothing it brings in is used. An import of types alone does not: `import type`, names from a `.d.ts` file with no code beside it, and a Python import under `if TYPE_CHECKING:`.
- On an outside station, a call is an import of one of its `packages`. Modules that ship with Node, such as `child_process`, can be listed too. List the packages: without them an outside station is matched by name, which is easier to get past.

A `must` rule is judged when a pull request changes a file of its station. On an outside station, that is a changed file that imports one of its `packages`; an outside station with no `packages` is judged on every pull request.

- A Diffora older than a rule kind refuses a station file that has it, so upgrade every copy that reads the file before adding one.

## Globs

- They are matched against repo-relative paths with forward slashes, and are case-sensitive.
- `*` matches within one folder level. `**` matches any depth.
- `**` must be a whole path segment (`src/**`, not `src/a**`).
- A glob cannot start or end with `/`. To match a folder, write `src/payments/**`.
- There is no negation and no "most specific glob wins". When one station's folder sits inside another's, the outer glob must stop short of it. If `search` owns `src/app/search/**`, then `app` owns `src/app/*` and `src/app/api/**`, not `src/app/**`.

## Edges

| Field | Required | Rule |
| --- | --- | --- |
| `from` | yes | A station id |
| `to` | yes | A station id, different from `from` |
| `label` | no | A few words about what the line does, up to 30 characters. Optional, but the map reads much better with one |
| `prov` | no | Where the claim comes from: `code` (proven by the scanner), `asserted` (a person says so, for links the code cannot show) or `inferred` (an LLM guessed). Leave it out to have the line checked against the code |

- The arrow points the way work moves. A caller points at the station it calls.
- There is one edge per pair of stations. If the same pair needs two things said, combine them in one label ("charges and refunds").
- `diffora verify` draws an `asserted` line dashed and never flags it as wrong.

## Who owns each file

Every file is checked against the globs of all stations and `hide`:

| The file matches | Result |
| --- | --- |
| Exactly one station | Owned by that station |
| `hide` only | Not drawn, and ignored in PRs |
| More than one station, or a station and `hide` | Error: `double-claimed-file` |
| Nothing | Warning: `unowned-file` |

A changed file that matches nothing shows on the map as **Unowned**. It is a warning, not an error, because a PR can add a folder before the station file catches up. Put noise such as CI config or docs in `hide`.

## Comments

YAML `#` comments are allowed. A guess in an LLM draft is marked `# TODO(confirm): <question>` on the line above. `diffora check` reports how many `TODO(confirm)` marks remain.

## Problems `check` reports

| Code | Level | Meaning |
| --- | --- | --- |
| `bad-yaml` | error | Not valid in the supported YAML subset (tabs, anchors, unclosed brackets, bad indentation, nested list items such as `- - x`, an unquoted block value holding `: ` or ending in `:`, a `\u` without four hex digits that name a character) |
| `duplicate-key` | error | A key appears twice in one mapping |
| `bad-shape` | error | A value has the wrong type, or `files` is an empty list |
| `missing-field` | error | A required key is missing |
| `unknown-key` | error | A key that is not in this reference |
| `bad-name` | error | A station name longer than 28 characters |
| `bad-group` | error | A `group` that is empty or longer than 28 characters |
| `similar-group` | warning | Two group names that differ only by case or spacing |
| `bad-packages` | error | A `packages` entry that is empty or has spaces |
| `bad-glob` | error | A glob that is empty, starts or ends with `/`, or uses `**` inside a segment |
| `bad-slug` | error | A station id not in the allowed format |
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
| `conflicting-edge` | error | The same pair appears twice with different labels |
| `orphan-station` | warning | A station appears in no edge |

Run `diffora check` after every edit. It reports every problem in one run rather than stopping at the first.
