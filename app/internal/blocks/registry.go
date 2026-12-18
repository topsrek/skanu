package blocks

import (
	"context"
	"fmt"

	"skanu/app/internal/core"
)

type runFunc func(ctx context.Context, env *Env, in RunInput) (RunOutput, error)

type block struct {
	spec BlockSpec
	env  *Env
	run  runFunc
}

func (b *block) Spec() BlockSpec { return b.spec }

func (b *block) Run(ctx context.Context, in RunInput) (RunOutput, error) {
	if b.run == nil {
		return RunOutput{}, fmt.Errorf("Baustein %s ist noch nicht umgesetzt", b.spec.Type)
	}
	return b.run(ctx, b.env, in)
}

// Classifier klassifiziert Text und Bild. *vision.Client erfüllt das.
type Classifier interface {
	Classify(ctx context.Context, text string, jpg []byte, types map[string]string) (typ string, confidence float64, probs map[string]float64, err error)
}

// Env is what the blocks need from the app.
// Vision ist gesetzt, wenn ein Test oder die App die Ausrichtung selbst klassifizieren lässt.
// Sonst nimmt auto_drehen den Liquid-Client aus den Einstellungen.
type Env struct {
	Deps   core.Deps
	Vision Classifier
}

// impls is filled by the implementation files in this package.
var impls = map[string]runFunc{}

// New builds the fixed registry of all blocks.
func New(deps core.Deps) Registry {
	env := &Env{Deps: deps}
	r := Registry{}
	for t, spec := range Specs {
		r[t] = &block{spec: spec, env: env, run: impls[t]}
	}
	return r
}
