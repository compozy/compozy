package httpapi

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/voice/localmodel"
)

func TestHTTPVoiceModelStoreInjection(t *testing.T) {
	t.Parallel()

	t.Run("Should serve the injected store from every handler set", func(t *testing.T) {
		t.Parallel()
		// The store lives outside the home directory, so a handler that built its own store
		// under the home would report the model absent.
		root := t.TempDir()
		if err := os.MkdirAll(filepath.Join(root, localmodel.ModelRevision), 0o700); err != nil {
			t.Fatalf("create model dir: %v", err)
		}
		marker := filepath.Join(root, localmodel.ModelRevision, "complete")
		if err := os.WriteFile(marker, []byte(localmodel.ModelRevision+"\n"), 0o600); err != nil {
			t.Fatalf("write ready marker: %v", err)
		}
		// An empty manifest leaves the marker as the only thing a ready store needs.
		store := localmodel.NewStore(t.Context(), root, localmodel.WithFiles(nil))
		t.Cleanup(func() {
			if err := store.Close(context.WithoutCancel(t.Context())); err != nil {
				t.Errorf("close voice model store: %v", err)
			}
		})
		// Local HTTP and the remote operator router each build their own handler set.
		for _, name := range []string{"local", "remote"} {
			cfg := testConfigForTest(newTestHomePaths(t))
			handlers := newHandlers(&handlerConfig{
				voiceModels:  store,
				staticFS:     mustStaticFS(t),
				config:       cfg,
				boundHost:    "127.0.0.1",
				logger:       discardLogger(),
				startedAt:    time.Date(2026, 4, 3, 12, 0, 0, 0, time.UTC),
				agentLoader:  compozyconfig.LoadAgentDef,
				httpPort:     cfg.HTTP.Port,
				workspaces:   stubWorkspaceService{},
				pollInterval: 5 * time.Millisecond,
			})
			recorder := performRequest(t, newTestRouter(t, handlers), http.MethodGet, contract.VoiceLocalModelPath, nil)
			if recorder.Code != http.StatusOK {
				t.Fatalf("%s: status = %d, want 200; body=%s", name, recorder.Code, recorder.Body.String())
			}
			var payload contract.VoiceLocalModelResponse
			decodeJSONResponse(t, recorder, &payload)
			if payload.State != contract.VoiceLocalModelReady {
				t.Fatalf("%s: model = %+v, want the injected store ready", name, payload)
			}
		}
	})
}
