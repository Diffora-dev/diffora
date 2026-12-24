//go:build !notreesitter

package symbols

import (
	"testing"

	"github.com/Diffora-dev/diffora/internal/parsers/javasrc"
	"github.com/Diffora-dev/diffora/internal/parsers/lang"
	"github.com/Diffora-dev/diffora/internal/parsers/pysrc"
)

func TestPassingAClassMemberLandsOnTheMember(t *testing.T) {
	for _, c := range []struct {
		name   string
		parser lang.Parser
		files  [][2]string
		from   string
		to     string
		def    string
	}{
		{"python", pysrc.New(), [][2]string{
			{"lib/__init__.py", ""},
			{"lib/shapes.py", "class Baz:\n    def make(self):\n        return 1\n"},
			{"web/main.py", "from lib.shapes import Baz\n\nxs = list(map(Baz.make, [1]))\n"},
		}, "web/main.py", "lib/shapes.py", "Baz.make"},
		{"java", javasrc.New(), [][2]string{
			{"lib/src/main/java/com/foo/model/Baz.java", "package com.foo.model;\n\npublic class Baz {\n  public static Baz make(int x) { return null; }\n}\n"},
			{"client/src/main/java/com/foo/Main.java", "package com.foo;\n\nimport com.foo.model.Baz;\n\nclass Main {\n  void run(java.util.List<Integer> xs) { xs.stream().map(Baz::make); }\n}\n"},
		}, "client/src/main/java/com/foo/Main.java", "lib/src/main/java/com/foo/model/Baz.java", "Baz.make"},
	} {
		var files []lang.File
		for _, s := range c.files {
			f, err := c.parser.Parse(s[0], []byte(s[1]))
			if err != nil || f.HasError {
				t.Fatalf("%s: parse %s: %v %v", c.name, s[0], err, f.ErrorSpots)
			}
			files = append(files, f)
		}
		refs := index(files, nil).ResolveRefs(c.from)
		if len(refs) != 1 || !refs[0].Found || refs[0].To != c.to || refs[0].Def.Name != c.def {
			t.Errorf("%s: got %+v, want one use landing on %s in %s", c.name, refs, c.def, c.to)
		}
	}
}
