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
