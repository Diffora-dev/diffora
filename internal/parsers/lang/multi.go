package lang

// Multi reads files of several languages: each file goes to the first parser
// that handles it.
type Multi []Parser

// Handles reports whether any of the parsers reads the file at path.
func (m Multi) Handles(path string) bool {
	for _, p := range m {
		if p.Handles(path) {
			return true
		}
	}
	return false
}

// Parse hands the file to the first parser that handles it.
func (m Multi) Parse(path string, src []byte) (File, error) {
	for _, p := range m {
		if p.Handles(path) {
			return p.Parse(path, src)
		}
	}
	return File{Path: path}, nil
}
