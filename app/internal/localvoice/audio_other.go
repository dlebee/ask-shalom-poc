//go:build !darwin

package localvoice

import (
	"context"
	"errors"
)

const onlyMac = "Voice works only on a Mac for now."

func micProblem() string { return onlyMac }

type mic struct {
	raw  bool
	lock string
}

func (mic) Open(context.Context) (<-chan []float32, error) { return nil, errors.New(onlyMac) }

type speakers struct{}

func (speakers) Play(context.Context, string) error { return errors.New(onlyMac) }

func render(context.Context, string) ([]float32, int, error) { return nil, 0, errNoSynth }
