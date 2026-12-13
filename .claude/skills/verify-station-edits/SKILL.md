---
name: verify-station-edits
description: Check that an edit saved to .diffora/stations.yaml from the map page (Give an owner…, moving a file's claim, renaming, regrouping, adding/removing/relabelling lines) changes the station of exactly the files the author chose and no other. Use before merging any change to internal/server/stationedit, the station checker (internal/stationfile/stations/check.go), glob matching (internal/stationfile/glob), file placement (internal/prcheck/match Match) or the save path (internal/server/stationsave.go).
---

# Verify station-file edits keep ownership

## The property, and why it matters

**Property.** When the page saves an edit to the station file, every file in the repo ends up on the station the author asked for (a moved file on its new station, a claimed unowned file on the claiming station), and every other file stays on the station it was on.

**Harm if it breaks.** The station file is committed and read by every later review. An edit that quietly moves other files makes every future map place those files on the wrong station, or into Unowned, and reviewers trust the wrong picture. The save dialog shows a diff, but a one-character change inside a long `files:` list is easy to miss.

## How it is checked

Go's built-in fuzzer runs the real code, so there is nothing to install beyond Go. `internal/server/stationedit/ownership_fuzz_test.go` builds station files in the shapes authors write (quoted and bare list items, padded columns, spaces inside brackets, trailing comments that themselves contain `files: [...]`, `files` before or after `group`, an outside station, an optional `hide`) over a fixed 10-file repo. It applies one to three edits of every kind the page sends, then does what `editStationFile` in `internal/server/stationsave.go` does: `stationedit.Apply`, then `stations.Check` with the repo's files, and treats a result with any error as not saved. For every saved result it asks `match.Match` (the function `diffora match` and the page use to place files) where each file lands before and after, and compares with what the edit asked for. The oracle never parses the text the way stationedit does.

A tool that checks every input was not used: no verifier runs on this Go code at reasonable cost, so this is generated-input testing of the real functions, not a proof.

## Run it

```bash
# every change to the covered code: 60 s of fuzzing (~9 million cases on an M-series Mac)
go test ./internal/server/stationedit -run '^$' -fuzz FuzzSavedEditKeepsOwnership -fuzztime 60s
```

The seeds and every saved counterexample in `internal/server/stationedit/testdata/fuzz/FuzzSavedEditKeepsOwnership/` also run in plain `go test ./...` (and so in CI), in well under a second.

`PASS` means no counterexample in that run. A failure prints the file, where it was, where the edit asked for it, where the saved file puts it, the edit, and the whole station file before and after, and writes the input to `internal/server/stationedit/testdata/fuzz/FuzzSavedEditKeepsOwnership/<hash>`. Re-run one with `go test ./internal/server/stationedit -run 'FuzzSavedEditKeepsOwnership/<hash>' -v`.

## Reading a failure: real bug or test bug

Read the printed before/after text yourself and decide which file is right.

- **Real bug** (most failures): the after text visibly gives a file to a station the edit did not name, or drops a file the edit did not touch, and `diffora check` would accept it. Example of the shape: renaming `checkout` to `"id: payments"` and then moving `src/refunds/e.py` to `payments` put the file in checkout's list. Report it with that sequence, in those words. Do not loosen the property, the generator or `expected` to make it pass, and do not change product code unless the user asks. Keep the saved `testdata/fuzz` file: once fixed it is a regression test.
- **Test bug**: the after text is what a careful author would want, and `expected` in the test is wrong about it. Known semantics `expected` encodes: `Apply` runs every `Move` before every `Claim`, whatever order the page sent; a `Claim` gives a path or pattern only the files that were **Unowned** (a claimed file another station owns makes `Check` report `double-claimed-file`, so it is never saved); hidden files stay hidden. If a deliberate product change alters these, update `expected` and the coverage record below in the same change.
- **Skip lines** (`the generated file is not valid to begin with`) are generator cases with overlapping globs. Many skips are normal; if nearly every case skips after a change to the checker, the generator no longer builds valid files and the check has gone blind. Run `go test ./internal/server/stationedit -run FuzzSavedEditKeepsOwnership -v`: most seeds must say `PASS`, not `SKIP`.

## Proving the check can still fail

After changing the test or the generator, break the code on purpose and confirm the fuzzer catches it within the 60 s run, then restore. Mutations that were caught when this skill was written (at the sync commit below):

1. `stationAt` finds the station with `strings.Contains(l, "id: "+id)` instead of comparing the parsed `id`: caught in ~12 s (a station renamed to `id: payments` receives the move).
2. `claimFiles` locates the list with `strings.LastIndex(l, "files: [")`, so it edits the trailing comment: caught in under 1 s.
3. `moveFile` appends to an earlier station with a files list instead of the target: caught in under 1 s.

Make a scratch copy first (`cp internal/server/stationedit/stationedit.go /tmp/se.go`), restore it after (`cp /tmp/se.go internal/server/stationedit/stationedit.go && git diff --stat internal/server/stationedit/stationedit.go` printing nothing), and delete any `testdata/fuzz` file the mutant produced that also fails on the restored code (one that passes may stay as a seed).

A mutation that makes `Apply` return an error (for example, the field splitter ignoring quotes) is **not** caught, by design: a refused edit writes nothing, so ownership is safe. Its unit tests in `stationedit_test.go` cover that.

## What this does not cover

- Only one-line flow mappings (`- {id: …, files: […]}`), the only station shape `stationedit` edits; any other shape makes `Apply` refuse, which is safe.
- `AddStation` edits (a new station with its own globs) are not generated.
- A fixed 10-file repo and the glob pool in the test; files and globs outside them are not exercised.
- `editStationFile`'s sequence is reproduced in the test, not called: its JSON decoding, the "PR ships its own station file" refusal, `.orig` backup and atomic write are not checked here.
- Comments and column alignment staying intact, the preview diff, and the page's drag-and-drop are out of scope (see `verify-diffora` for the page).
- It is bounded by fuzzing time: a pass means none of the cases tried broke the property, not that none can.

## Coverage record

| Check | Covers |
| --- | --- |
| `FuzzSavedEditKeepsOwnership` | `internal/server/stationedit/stationedit.go`: `Apply`, `fields`, `get`, `unquote`, `stationAt`, `setStationField`, `setEdgeLabel`, `removeEdge`, `addEdge`, `moveFile`, `claimFiles`, `OKClaimPath`, `dropItem`, `quote` |
| (as the save gate) | `internal/stationfile/stations/check.go` `Check` (in particular `double-claimed-file` and the other error codes), `internal/stationfile/yamlsubset` |
| (as the oracle) | `internal/prcheck/match/match.go` `Match`, `internal/stationfile/glob/glob.go` `Compile`/`Match` |
| (reproduced, not called) | `internal/server/stationsave.go` `editStationFile`: Apply → Check → write only with no errors |

**Sync commit: `3b578f88cc5dd21e622058c5c0545380a15af8c8`.** At this commit the test was confirmed to describe the code above. To see whether it needs another look:

```bash
git log --oneline 3b578f88cc5dd21e622058c5c0545380a15af8c8..HEAD -- internal/server/stationedit internal/stationfile/stations/check.go internal/prcheck/match/match.go internal/stationfile/glob internal/server/stationsave.go internal/stationfile/yamlsubset
```

If that lists commits, read their diffs against the "How it is checked" and "Reading a failure" sections: new edit kinds, a changed order in `Apply`, new checker errors, or changed placement rules need the generator or `expected` updated. Move the sync commit forward, in this file, only after you have confirmed the test describes the code at the new commit and the 60 s run passes.
