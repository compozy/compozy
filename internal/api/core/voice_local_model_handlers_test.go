package core_test

// Suite: on-device dictation model core handlers
// Invariant: the model is downloaded only on request, and no file is served before every file matched its digest.
// Boundary IN: status read, removal, and model file reads.
// Boundary OUT: the download itself, covered by the localmodel store tests.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/api/testutil"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/voice/localmodel"
	"github.com/gin-gonic/gin"
)

func newVoiceLocalModelEngine(t *testing.T) *gin.Engine {
	t.Helper()
	paths := testutil.NewTestHomePaths(t)
	cfg := testutil.ConfigForTest(paths)
	cfg.Session.Voice = config.DefaultSessionVoiceConfig()
	cfg.Session.Voice.Language = " pt "
	store := localmodel.NewStore(t.Context(), filepath.Join(paths.HomeDir, config.VoiceModelsDirName))
	t.Cleanup(func() {
		if err := store.Close(context.WithoutCancel(t.Context())); err != nil {
			t.Errorf("close voice model store: %v", err)
		}
	})
	handlers := core.NewBaseHandlers(
		&core.BaseHandlerConfig{Config: cfg, HomePaths: paths, MaskInternalErrors: false, VoiceModels: store},
	)
	engine := gin.New()
	engine.GET(contract.VoiceStatusPath, handlers.GetVoiceStatus)
	engine.GET(contract.VoiceLocalModelPath, handlers.GetVoiceLocalModel)
	engine.DELETE(contract.VoiceLocalModelPath, handlers.RemoveVoiceLocalModel)
	engine.GET("/api/voice/local-model/files/*file", handlers.ReadVoiceLocalModelFile)
	return engine
}

func serveVoiceLocalModel(t *testing.T, engine *gin.Engine, method, path string) *httptest.ResponseRecorder {
	t.Helper()
	recorder := httptest.NewRecorder()
	engine.ServeHTTP(recorder, httptest.NewRequestWithContext(t.Context(), method, path, http.NoBody))
	return recorder
}

func TestVoiceLocalModelHandlers(t *testing.T) {
	t.Parallel()

	t.Run("Should report a model that was never downloaded with its full size", func(t *testing.T) {
		t.Parallel()
		engine := newVoiceLocalModelEngine(t)
		recorder := serveVoiceLocalModel(t, engine, http.MethodGet, contract.VoiceLocalModelPath)
		if recorder.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200: %s", recorder.Code, recorder.Body.String())
		}
		var got contract.VoiceLocalModelResponse
		if err := json.Unmarshal(recorder.Body.Bytes(), &got); err != nil {
			t.Fatalf("decode: %v", err)
		}
		want := localmodel.TotalBytes(localmodel.Files())
		if got.State != contract.VoiceLocalModelAbsent || got.TotalBytes != want || got.DownloadedBytes != 0 {
			t.Fatalf("model = %+v, want absent with total %d", got, want)
		}
	})

	t.Run("Should refuse to serve a model file before the download completes", func(t *testing.T) {
		t.Parallel()
		engine := newVoiceLocalModelEngine(t)
		path := "/api/voice/local-model/files/model/config.json"
		recorder := serveVoiceLocalModel(t, engine, http.MethodGet, path)
		if recorder.Code != http.StatusConflict {
			t.Fatalf("status = %d, want 409: %s", recorder.Code, recorder.Body.String())
		}
		var got contract.ErrorPayload
		if err := json.Unmarshal(recorder.Body.Bytes(), &got); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if !strings.Contains(got.Error, localmodel.ErrNotReady.Error()) {
			t.Fatalf("error = %q, want %q", got.Error, localmodel.ErrNotReady)
		}
	})

	t.Run("Should remove a model that is absent without error", func(t *testing.T) {
		t.Parallel()
		engine := newVoiceLocalModelEngine(t)
		recorder := serveVoiceLocalModel(t, engine, http.MethodDelete, contract.VoiceLocalModelPath)
		if recorder.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200: %s", recorder.Code, recorder.Body.String())
		}
		var got contract.VoiceLocalModelResponse
		if err := json.Unmarshal(recorder.Body.Bytes(), &got); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if got.State != contract.VoiceLocalModelAbsent || got.DownloadedBytes != 0 {
			t.Fatalf("model after removal = %+v, want absent with zero bytes", got)
		}
	})

	t.Run("Should answer 500 when no model store was injected", func(t *testing.T) {
		t.Parallel()
		paths := testutil.NewTestHomePaths(t)
		handlers := core.NewBaseHandlers(
			&core.BaseHandlerConfig{Config: testutil.ConfigForTest(paths), HomePaths: paths},
		)
		engine := gin.New()
		engine.GET(contract.VoiceLocalModelPath, handlers.GetVoiceLocalModel)
		recorder := serveVoiceLocalModel(t, engine, http.MethodGet, contract.VoiceLocalModelPath)
		if recorder.Code != http.StatusInternalServerError {
			t.Fatalf("status = %d, want 500: %s", recorder.Code, recorder.Body.String())
		}
	})

	t.Run("Should tell the browser engine the configured language", func(t *testing.T) {
		t.Parallel()
		engine := newVoiceLocalModelEngine(t)
		recorder := serveVoiceLocalModel(t, engine, http.MethodGet, contract.VoiceStatusPath)
		if recorder.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200: %s", recorder.Code, recorder.Body.String())
		}
		var got contract.VoiceStatusResponse
		if err := json.Unmarshal(recorder.Body.Bytes(), &got); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if got.Enabled || got.Language != "pt" {
			t.Fatalf("status = %+v, want disabled endpoint with language pt", got)
		}
	})
}
