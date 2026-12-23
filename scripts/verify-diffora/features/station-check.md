# Check a station file

`diffora check` validates `.diffora/stations.yaml` against the repo's files and reports errors, warnings and TODO(confirm) items, with exit code 0 (no errors), 1 (errors) or 2 (could not run).

## Sub-features

- `check-clean` reports a summary line and per-problem lines for a valid file; warnings keep exit 0.
- `check-unowned` warns `unowned-file` for a file no station owns.
- `check-error` reports `error line N <code>` for a broken file and exits 1.
- `check-sha` checks the station file and the file list at another commit.
- `check-cannot-run` exits 2 with a message when the file cannot be read.

## How to get to it (user POV)

- `diffora check` inside a repo, or `diffora check -C <repo>`.
- `diffora check -C <repo> -sha <rev>` for an earlier commit.
- `diffora check -C <repo> -file <path>` for a station file elsewhere.
- Indirectly: `init` and `match`/`map` run the same checker and stop on errors.

## Driving it with shell

Preconditions:

- Baseline from the README; `$DV_FX` is on branch `pr` (as `launch.sh` leaves it) with a clean tree.

- **Clean with warning.** Run `$DV_BIN check -C "$DV_FX"`. Exit 0; stdout starts `.diffora/stations.yaml: 0 errors, 1 warnings, 0 TODO(confirm)` and has `warning unowned-file src/refunds/policy.py`.
- **At another commit.** Run `$DV_BIN check -C "$DV_FX" -sha main`. Exit 0; `0 errors, 0 warnings` (the unowned file is only on `pr`).
- **Error.** Run `sed -i '' 's/to: stripe/to: strpe/' "$DV_FX/.diffora/stations.yaml"` then `$DV_BIN check -C "$DV_FX"`. Exit 1; `error line 9 unresolved-ref edge names "strpe", which is not a station`, plus `orphan-station` for `stripe`. Restore with `git -C "$DV_FX" checkout .diffora/stations.yaml`.
- **Cannot run.** Run `$DV_BIN check -C /nonexistent`. Exit 2; stderr `diffora: cannot read .diffora/stations.yaml: ...`.
- **Proof.** Save each command, its output and `exit=$?` to `$DV_EVIDENCE/check-<sub-feature>.txt`, and finish with `git -C "$DV_FX" status --short` printing nothing.

## Gotchas

- Without `-sha`, check reads the station file from the working tree but the file list from `HEAD`: an uncommitted new file is not "unowned" until committed.
- The summary says `1 warnings` (no singular). Match the literal text.
- Station file on `main` hides `src/__init__.py`; without that, every run warns about it. If the fixture changes, update the expected counts here.
