//go:build !notreesitter

package trace

import (
	"slices"
	"sort"
	"strings"
	"testing"
)

func TestTrivialLinesByLanguage(t *testing.T) {
	cases := []struct {
		name, path string
		src        []string
		want       []int
	}{
		{"python comment lines are trivial", "a.py", []string{
			"# top",
			"def f():",
			"    # indented",
			"    return 1  # note",
		}, []int{1, 3}},
		{"python docstrings are trivial, other strings are not", "a.py", []string{
			`"""Module.`,
			``,
			`# still the docstring`,
			`"""`,
			`class C:`,
			`    """Class."""`,
			`    def f(self):`,
			`        # before`,
			`        r"""Function.`,
			`        """`,
			`        s = """`,
			`# not a comment`,
			``,
			`"""`,
			`        """not first"""`,
			`def g():`,
			`    f"""{run()}"""`,
			`def h():`,
			`    """Doc."""; run()`,
		}, []int{1, 2, 3, 4, 6, 8, 9, 10}},
		{"python floor division is code", "a.py", []string{
			"x = (10",
			"     // 3)",
		}, nil},
		{"comment markers inside multi-line strings are code: ts", "a.tsx", []string{
			"const u = `",
			"//cdn.example.com",
			"/* open",
			"`",
			"run()",
			"// real",
		}, []int{6}},
		{"comment markers inside multi-line strings are code: go", "a.go", []string{
			"package a",
			"var u = `",
			"//cdn.example.com",
			"/* open",
			"`",
			"var v = 1",
			"// real",
		}, []int{7}},
		{"comment markers inside multi-line strings are code: java", "A.java", []string{
			`class A {`,
			`  String u = """`,
			`      //cdn.example.com`,
			`      /* open`,
			`      """;`,
			`  int v;`,
			`  // real`,
			`  /* block`,
			`   */`,
			`}`,
		}, []int{7, 8, 9}},
		{"directive text in code or a string is code", "a.py", []string{
			"y = '''",
			"'use client'",
			"'''",
			"x = [",
			"'use server'",
			"]",
		}, nil},
		{"directive inside a template string is code", "a.ts", []string{
			"'use strict';",
			"const u = `",
			"'use client'",
			"`",
		}, []int{1}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var got []int
			for n := range TrivialLines(c.path, []byte(strings.Join(c.src, "\n"))) {
				got = append(got, n)
			}
			sort.Ints(got)
			if !slices.Equal(got, c.want) {
				t.Errorf("trivial lines %v, want %v", got, c.want)
			}
		})
	}
}
