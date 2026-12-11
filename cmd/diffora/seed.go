package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/Diffora-dev/diffora/internal/ai/draft"
	"github.com/Diffora-dev/diffora/internal/codeanalysis/scan"
	"github.com/Diffora-dev/diffora/internal/parsers"
	"github.com/Diffora-dev/diffora/internal/stationfile/stations"
)

// seedFromCode completes a clean draft with what the code shows: the
// connections the model missed are added (prov: code) and the lines the code
// does not back are marked prov: inferred. It needs the source readers (tree-sitter), so
// a build without it leaves the draft as the model wrote it. If anything goes
// wrong the draft is kept as it was.
func seedFromCode(dir string, files []string, o *draft.Outcome, errw io.Writer, lg *draft.Log) {
	if parsers.New == nil {
		lg.Printf("seeding from the code skipped: this build has no parser")
		return
	}
	read := func(f string) ([]byte, error) { return os.ReadFile(filepath.Join(dir, f)) }
	sc, err := scan.Build(files, read, o.Result, parsers.New())
	if err != nil {
		lg.Printf("seeding from the code skipped: %v", err)
		return
	}
	rep := verifyScan(o.Result, sc)
	y, st := draft.Seed(o.YAML, rep)
	if st == (draft.SeedStats{}) {
		lg.Printf("seeding from the code: nothing to add")
		return
	}
	res := stations.Check(y, files)
	if res.Errors() > 0 {
		lg.Printf("seeding from the code skipped: the result had %d errors", res.Errors())
		return
	}
	o.YAML, o.Result = y, res
	lg.Printf("seeded from the code: %d edges added, %d lines marked inferred", st.Added, st.Inferred)
	fmt.Fprintf(errw, "Added %d connections the code shows (prov: code); marked %d lines the code does not back as prov: inferred.\n", st.Added, st.Inferred)
}

// scanEvidence returns a function that scans a draft against the code and
// describes how well the code backs each edge, for the reviewer agent. It
// returns nil when this build has no source readers.
func scanEvidence(dir string, files []string) func(draft.Outcome) string {
	if parsers.New == nil {
		return nil
	}
	return func(o draft.Outcome) string {
		read := func(f string) ([]byte, error) { return os.ReadFile(filepath.Join(dir, f)) }
		sc, err := scan.Build(files, read, o.Result, parsers.New())
		if err != nil {
			return ""
		}
		return draft.Evidence(verifyScan(o.Result, sc))
	}
}
