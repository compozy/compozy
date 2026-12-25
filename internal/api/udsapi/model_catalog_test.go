package udsapi

import (
	"context"
	"net/http"
	"testing"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/modelcatalog"
)

func TestUDSModelCatalogRoutes(t *testing.T) {
	t.Parallel()

	t.Run("Should expose native provider model list route", func(t *testing.T) {
		t.Parallel()

		service := &udsModelCatalogServiceSpy{
			listModelsFn: func(_ context.Context, opts modelcatalog.ListOptions) ([]modelcatalog.Model, error) {
				if got, want := opts.ProviderID, "codex"; got != want {
					t.Fatalf("ProviderID = %q, want %q", got, want)
				}
				return []modelcatalog.Model{udsSeedCatalogModel("codex", "gpt-5.4")}, nil
			},
		}
		engine := newTestRouter(t, newHandlers(&handlerConfig{modelCatalog: service}))

		recorder := performRequest(
			t,
			engine,
			http.MethodGet,
			"/api/model-catalog/providers/codex/models",
			nil,
		)
		if recorder.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body=%s", recorder.Code, recorder.Body.String())
		}
		var payload contract.ProviderModelListResponse
		decodeJSONResponse(t, recorder, &payload)
		if len(payload.Models) != 1 || payload.Models[0].ProviderID != "codex" {
			t.Fatalf("payload = %#v, want codex model", payload)
		}
	})

	t.Run("Should not register OpenAI model projection", func(t *testing.T) {
		t.Parallel()

		engine := newTestRouter(t, newHandlers(&handlerConfig{modelCatalog: &udsModelCatalogServiceSpy{}}))

		recorder := performRequest(t, engine, http.MethodGet, "/api/openai/v1/models", nil)
		if recorder.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want 404; body=%s", recorder.Code, recorder.Body.String())
		}
		var payload contract.ErrorPayload
		decodeJSONResponse(t, recorder, &payload)
		if payload.Code != "route_not_found" || payload.Error == "" {
			t.Fatalf("payload = %#v, want route_not_found with a text", payload)
		}
	})
}

type udsModelCatalogServiceSpy struct {
	listModelsFn       func(context.Context, modelcatalog.ListOptions) ([]modelcatalog.Model, error)
	refreshFn          func(context.Context, modelcatalog.RefreshOptions) ([]modelcatalog.SourceStatus, error)
	listSourceStatusFn func(context.Context, modelcatalog.StatusOptions) ([]modelcatalog.SourceStatus, error)
}

func (s *udsModelCatalogServiceSpy) ListModels(
	ctx context.Context,
	opts modelcatalog.ListOptions,
) ([]modelcatalog.Model, error) {
	if s.listModelsFn != nil {
		return s.listModelsFn(ctx, opts)
	}
	return nil, nil
}

func (s *udsModelCatalogServiceSpy) Refresh(
	ctx context.Context,
	opts modelcatalog.RefreshOptions,
) ([]modelcatalog.SourceStatus, error) {
	if s.refreshFn != nil {
		return s.refreshFn(ctx, opts)
	}
	return nil, nil
}

func (s *udsModelCatalogServiceSpy) ListSourceStatus(
	ctx context.Context,
	opts modelcatalog.StatusOptions,
) ([]modelcatalog.SourceStatus, error) {
	if s.listSourceStatusFn != nil {
		return s.listSourceStatusFn(ctx, opts)
	}
	return nil, nil
}

func udsSeedCatalogModel(providerID string, modelID string) modelcatalog.Model {
	available := true
	return modelcatalog.Model{
		ProviderID:        providerID,
		ModelID:           modelID,
		Available:         &available,
		AvailabilityState: modelcatalog.AvailabilityStateAvailableLive,
		Sources: []modelcatalog.SourceRef{
			{SourceID: modelcatalog.SourceIDConfig, SourceKind: modelcatalog.SourceKindConfig},
		},
	}
}
