// Package hostmodel detects the hardware model without a machine identifier.
package hostmodel

import (
	"context"
	"time"

	"github.com/compozy/compozy/internal/remoteproto"
)

// Model describes the computer that runs the daemon. Unknown fields are empty.
type Model struct {
	DeviceKind string
	Name       string
}

// Read returns an empty model on failure or after two seconds.
func Read(ctx context.Context) Model {
	return read(ctx, detect)
}

func read(ctx context.Context, probe func(context.Context) Model) Model {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if ctx.Err() != nil {
		return Model{}
	}

	// A registry or sysfs read cannot observe cancellation.
	result := make(chan Model, 1)
	go func() { result <- probe(ctx) }()
	select {
	case model := <-result:
		if ctx.Err() == nil {
			return model
		}
	case <-ctx.Done():
	}
	return Model{}
}

// Clean accepts known device kinds and at most 64 printable characters per name.
func Clean(kind, name string) Model {
	kind, name = remoteproto.CleanMachine(kind, name)
	return Model{DeviceKind: kind, Name: name}
}
