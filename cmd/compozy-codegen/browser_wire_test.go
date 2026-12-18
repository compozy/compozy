package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	browserwire "github.com/compozy/compozy/internal/browser/wire"
)

func TestBrowserWire(t *testing.T) {
	t.Parallel()
	t.Run("Should publish the stream contract and report a stale TypeScript client", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		api := filepath.Join(dir, "openapi.json")
		output := filepath.Join(dir, "browser-wire.ts")
		if err := runWithPaths(t.Context(), []string{"browser-wire"}, api, "unused"); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(output)
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"BROWSER_WIRE", "BrowserServerMessageType", "BrowserClientMessageType", "BrowserReadMessageType"} {
			if !bytes.Contains(data, []byte(name)) {
				t.Errorf("missing generated export %s", name)
			}
		}
		if err := os.WriteFile(output, []byte("export const stale = true;\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		err = runWithPaths(t.Context(), []string{"browser-wire", "--check"}, api, "unused")
		if !errors.Is(err, ErrStaleGeneratedFile) {
			t.Fatalf("browser-wire --check error = %v, want stale file", err)
		}
	})
	t.Run("Should preserve the entire embedded manifest in the exported constant", func(t *testing.T) {
		t.Parallel()
		data, err := renderBrowserWire(browserwire.ProtocolManifest)
		if err != nil {
			t.Fatal(err)
		}
		_, tail, found := bytes.Cut(data, []byte("export const BROWSER_WIRE = "))
		payload, _, terminated := bytes.Cut(tail, []byte(" as const;"))
		if !found || !terminated {
			t.Fatal("missing protocol constant")
		}
		want, err := canonicalJSON(browserwire.ProtocolManifest)
		if err != nil {
			t.Fatal(err)
		}
		got, err := canonicalJSON(payload)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, want) {
			t.Fatalf("generated contract differs from protocol.json: %s", got)
		}
	})
	for _, tc := range []struct {
		name   string
		change func(*browserWireManifest)
	}{
		{"an unknown read message", func(m *browserWireManifest) { m.Read = append(m.Read, "unknown_read") }},
		{"a duplicated message", func(m *browserWireManifest) { m.Client = append(m.Client, m.Client[0]) }},
		{"a missing compression setting", func(m *browserWireManifest) { m.PerMessageDeflate = nil }},
		{"an invalid motion scale", func(m *browserWireManifest) { m.Limits.MotionScale = 0 }},
	} {
		t.Run("Should reject "+tc.name, func(t *testing.T) {
			t.Parallel()
			var m browserWireManifest
			if err := json.Unmarshal(browserwire.ProtocolManifest, &m); err != nil {
				t.Fatal(err)
			}
			tc.change(&m)
			if err := m.validate(); err == nil {
				t.Fatal("accepted invalid browser manifest")
			}
		})
	}
}
