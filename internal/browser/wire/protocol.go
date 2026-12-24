// Package wire implements the browser WebSocket protocol.
package wire

import (
	_ "embed"
	"encoding/json"
	"errors"
	"slices"
)

// ProtocolManifest supplies the same contract to the runtime and browser-wire generator.
//
//go:embed protocol.json
var ProtocolManifest []byte

type protocol struct {
	Server, Client, Read []string
	Control              struct{ Features []string }
	Limits               struct {
		MaxBuffered int     `json:"max_buffered_bytes"`
		Wide        int     `json:"max_in_flight_wide"`
		Standard    int     `json:"max_in_flight"`
		StillMS     int     `json:"still_delay_ms"`
		Scale       float64 `json:"motion_scale"`
	}
}

var spec = func() protocol {
	var p protocol
	if err := json.Unmarshal(ProtocolManifest, &p); err != nil {
		panic("invariant: invalid embedded browser protocol")
	}
	return p
}()

func ControlFeatures() []string { return slices.Clone(spec.Control.Features) }

var (
	ErrInvalidFrame = errors.New("invalid browser stream frame")
	ErrBackpressure = errors.New("browser stream buffer limit exceeded")
)

func messageType(data []byte, allowed []string) (string, error) {
	var header struct {
		Type string `json:"type"`
	}
	if len(data) > spec.Limits.MaxBuffered || json.Unmarshal(data, &header) != nil ||
		!slices.Contains(allowed, header.Type) {
		return "", ErrInvalidFrame
	}
	return header.Type, nil
}

// DecodeClient resolves permissions from the same type used for dispatch.
func DecodeClient(data []byte) (kind string, readOnly bool, err error) {
	kind, err = messageType(data, spec.Client)
	return kind, slices.Contains(spec.Read, kind), err
}
