package llm

import "context"

type Request struct {
	Prompt  string
	Dir     string
	Explore bool
	Log     *Log // may be nil
}

type Model interface {
	Name() string
	Complete(ctx context.Context, req Request) (string, error)
}

func WrittenBy(m Model) string {
	switch m := m.(type) {
	case API:
		return m.model()
	case OpenAI:
		return m.Model
	}
	return m.Name()
}

// Explores reports whether m can read the repo by itself. The API backends
// cannot; they are sent the file tree and key files instead.
func Explores(m Model) bool {
	switch m.(type) {
	case API, OpenAI:
		return false
	}
	return true
}
