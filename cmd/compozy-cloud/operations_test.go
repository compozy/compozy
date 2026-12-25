// SPDX-License-Identifier: FSL-1.1-MIT

package main

import (
	"bytes"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/klauspost/compress/s2"
)

// Invariant: a completed backup reports its kind, so the alert on a missing report names the backup that stopped.
func TestBackupHeartbeat(t *testing.T) {
	t.Parallel()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	t.Run("Should send the kind and environment of a completed backup", func(t *testing.T) {
		t.Parallel()
		received := make(chan []byte, 1)
		grafana := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			compressed, err := io.ReadAll(r.Body)
			if err != nil {
				t.Error(err)
			}
			series, err := s2.Decode(nil, compressed)
			if err != nil {
				t.Error(err)
			}
			received <- series
			w.WriteHeader(http.StatusNoContent)
		}))
		t.Cleanup(grafana.Close)
		getenv := testEnv(map[string]string{
			envEnvironment: development, envGrafanaURL: grafana.URL, envGrafanaUser: "user", envGrafanaToken: "token",
		})
		if err := run(t.Context(), []string{"backup", "heartbeat", "dump"}, getenv, io.Discard, logger); err != nil {
			t.Fatal(err)
		}
		series := <-received
		for _, want := range []string{"cloud_backup_last_success_timestamp_seconds", "dump", development} {
			if !bytes.Contains(series, []byte(want)) {
				t.Errorf("backup report has no %q", want)
			}
		}
	})

	t.Run("Should refuse a backup kind that no alert watches", func(t *testing.T) {
		t.Parallel()
		err := run(t.Context(), []string{"backup", "heartbeat", "weekly"}, testEnv(nil), io.Discard, logger)
		if err == nil || err.Error() != "backup heartbeat requires security-events or dump" {
			t.Fatalf("unknown backup kind returned %v", err)
		}
	})
}
