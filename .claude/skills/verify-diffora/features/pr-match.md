# Match a PR to stations

`diffora match` lists the files a PR changed (`git diff base...head`), places each on the station that owns it, shows files no station owns as Unowned, and reports which map lines the changed code crosses and which changed functions no test reaches.

## Sub-features

- `match-text` prints the per-station summary, the crossed lines and the test coverage of changed functions.
- `match-json` prints every station (touched or not), edges, unowned and hidden files: the data the map page reads.
- `match-unowned` puts an unowned changed file under `Unowned`.
- `match-empty` prints nothing on stdout and exits 0 when no files changed.

## How to get to it (user POV)

- `diffora match -base <rev>` (head defaults to `HEAD`), or with `-head <rev>`.
- `diffora match -base <rev> -json`.
- `-stations-rev <rev>` to read the station file from another commit.

## Driving it with shell

Preconditions:

- Baseline from the README.

- **Text report.** Run `$DV_BIN match -C "$DV_FX" -base main -head pr`. Exit 0. Stdout has `main...pr: 3 files changed`, `1 of 4 stations touched`, `payments 2 files` with `M src/payments/charge.py` and `A src/payments/refund.py`, `Unowned 1 file` with `A src/refunds/policy.py`, `checkout -> payments` with `src/payments/charge.py:1 charge_card is used by src/checkout/cart.py:7`, and `no test:` for `charge_card` and `refund`.
- **JSON.** Run `$DV_BIN match -C "$DV_FX" -base main -head pr -json | python3 -m json.tool`. Top-level keys include `stations`, `edges`, `unowned`, `hidden`, `total`, `traced`; `stations` has all 4 ids; `payments.changes` has the 2 files; `unowned` is `[{"path": "src/refunds/policy.py", "status": "A"}]`; `total` is 3.
- **No changes.** Run `$DV_BIN match -C "$DV_FX" -base main -head main`. Exit 0, empty stdout, one stderr line `no files changed between main and main ...`.
- **Proof.** Save each transcript with `exit=$?` to `$DV_EVIDENCE/match-<sub-feature>.txt`.

## Gotchas

- The crossed-line and test-coverage sections need the tree-sitter parser. A build with `-tags notreesitter` drops them; `launch.sh` builds with cgo, so they must appear.
- A saved scan result in `$DV_FX/.diffora/cache` is reused; pass `-rescan` after changing scanner code, or rerun `launch.sh`.
- Station file errors stop `match` with a pointer to `diffora check`; that is the expected behavior, not a match bug.
