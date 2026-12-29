// Package hostmodel detects the hardware model without a machine identifier.
package hostmodel

import (
	"context"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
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

var privateValue = regexp.MustCompile(
	`(?i)([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}|(serial( number)?|uuid|host ?name|user ?name|s/n)[:= ])`,
)

// Clean accepts known device kinds and at most 64 printable characters per name.
func Clean(kind, name string) Model {
	switch kind {
	case "macbook", "mac-studio", "mac-mini", "imac", "pc-laptop", "pc-tower", "server", "cloud":
	default:
		kind = ""
	}
	if privateValue.MatchString(name) {
		return Model{DeviceKind: kind}
	}
	var b strings.Builder
	count := 0
	for _, r := range strings.TrimSpace(name) {
		if r == utf8.RuneError || !unicode.IsPrint(r) {
			return Model{DeviceKind: kind}
		}
		b.WriteRune(r)
		count++
		if count == 64 {
			break
		}
	}
	return Model{DeviceKind: kind, Name: strings.TrimSpace(b.String())}
}
