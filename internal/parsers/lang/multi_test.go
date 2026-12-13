package lang

import "testing"

type stub struct{ ext, name string }

func (s stub) Handles(p string) bool { return len(p) > len(s.ext) && p[len(p)-len(s.ext):] == s.ext }
func (s stub) Parse(p string, _ []byte) (File, error) {
	return File{Path: p, Package: s.name}, nil
}

func TestMultiSendsEachFileToItsParser(t *testing.T) {
	m := Multi{stub{".py", "py"}, stub{".go", "go"}}
	if !m.Handles("a/b.py") || !m.Handles("x.go") || m.Handles("x.rb") {
		t.Fatal("Handles is wrong")
	}
	f, err := m.Parse("a/b.py", nil)
	if err != nil || f.Package != "py" {
		t.Fatalf("py: %+v %v", f, err)
	}
	if f, _ := m.Parse("x.go", nil); f.Package != "go" {
		t.Fatalf("go: %+v", f)
	}
	if f, err := m.Parse("x.rb", nil); err != nil || f.Path != "x.rb" || f.Package != "" {
		t.Fatalf("unhandled: %+v %v", f, err)
	}
}
