package stationedit

import "github.com/Diffora-dev/diffora/internal/server/stationedit"

type Ops = stationedit.Ops

func Apply(text string, o Ops) (string, error) { return stationedit.Apply(text, o) }
