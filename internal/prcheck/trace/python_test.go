//go:build !notreesitter

package trace

import (
	"testing"

	"github.com/Diffora-dev/diffora/internal/gitaccess/repo"
	"github.com/Diffora-dev/diffora/internal/parsers/lang"
	"github.com/Diffora-dev/diffora/internal/parsers/pysrc"
	"github.com/Diffora-dev/diffora/internal/parsers/symbols"
)

func TestPythonCallInNestedFunctionLightsPackage(t *testing.T) {
	const src = `import stripe

def retry(fn):
    def wrapper():
        stripe.charge()
    return wrapper
`
	f, err := pysrc.New().Parse("billing/retry.py", []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	ix := symbols.NewIndex([]lang.File{f}, symbols.Workspace{}, func(string) string { return "billing" })
	o := Run(Input{Index: ix, Changed: map[string][]repo.Range{"billing/retry.py": {{Start: 5, End: 5}}},
		Outside: func(_, spec string) []string {
			if spec == "stripe" {
				return []string{"stripe"}
			}
			return nil
		}})
	i, ok := find(o, "billing", "stripe")
	if !ok {
		t.Fatalf("billing->stripe not lit: %+v", o.Lits)
	}
	if why := o.Lits[i].Why; len(why) == 0 || why[0].Def != "retry" {
		t.Errorf("changed definition: %+v", why)
	}
}
