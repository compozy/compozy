package core

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/doctor"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/settings"
	"github.com/compozy/compozy/internal/store"
)

// StatusSnapshot returns the same runtime status payload used by /api/status.
func (h *BaseHandlers) StatusSnapshot(ctx context.Context) (contract.StatusPayload, error) {
	return h.statusPayload(ctx, "")
}

// DoctorSnapshot returns the same diagnostic payload used by /api/doctor with all probes enabled.
func (h *BaseHandlers) DoctorSnapshot(ctx context.Context) (contract.DoctorPayload, error) {
	return h.doctorPayload(ctx, doctor.RunOptions{
		Quiet: true,
		Env: doctor.ProbeEnv{
			Now: h.nowUTC,
		},
	}, true)
}

// ProviderListSnapshot returns the same provider inventory payload used by /api/providers.
func (h *BaseHandlers) ProviderListSnapshot(ctx context.Context) (contract.ProviderListResponse, error) {
	return h.providerListResponse(ctx, defaultProfileReadScope)
}

// ConfigApplyRecordsSnapshot returns recent config apply records for support bundles.
func (h *BaseHandlers) ConfigApplyRecordsSnapshot(
	ctx context.Context,
) (contract.ConfigApplyRecordsResponse, error) {
	if h.Settings == nil {
		return contract.ConfigApplyRecordsResponse{}, errors.New("api: settings service is required")
	}
	records, err := h.Settings.ListApplyRecords(ctx, settings.ApplyRecordFilter{Limit: 100})
	if err != nil {
		return contract.ConfigApplyRecordsResponse{}, fmt.Errorf("api: list config apply records: %w", err)
	}
	return ConfigApplyRecordsResponseFromRecords(records), nil
}

// EventSummariesSnapshot returns recent event summaries for support bundles, newest first.
func (h *BaseHandlers) EventSummariesSnapshot(ctx context.Context) (contract.LogsListResponse, error) {
	if h.Observer == nil {
		return contract.LogsListResponse{}, errors.New("api: observer is required")
	}
	page, err := store.ReadEventSummaryPage(ctx, store.EventSummaryQuery{
		ReadScope: store.ReadScope{AllProfiles: true},
		Limit:     500,
	}, h.Observer.QueryEvents)
	if err != nil {
		return contract.LogsListResponse{}, fmt.Errorf("api: query event summaries: %w", err)
	}
	response := logsListResponseFromPage(page)
	// The page holds the recent events in time order.
	slices.Reverse(response.Events)
	return response, nil
}

// SessionsSnapshot returns all known session payloads for support bundles, last updated first.
func (h *BaseHandlers) SessionsSnapshot(ctx context.Context) (contract.SessionsResponse, error) {
	if h.Sessions == nil {
		return contract.SessionsResponse{}, errors.New("api: session manager is required")
	}
	infos, err := h.Sessions.ListAll(ctx)
	if err != nil {
		return contract.SessionsResponse{}, fmt.Errorf("api: list sessions: %w", err)
	}
	newestFirst := slices.SortedFunc(slices.Values(infos), func(a, b *session.Info) int {
		return cmp.Or(b.UpdatedAt.Compare(a.UpdatedAt), cmp.Compare(a.ID, b.ID))
	})
	payloads := make([]contract.SessionPayload, 0, len(newestFirst))
	for _, info := range newestFirst {
		payloads = append(payloads, SessionPayloadFromInfo(info, h.Config.Session.Spawn.MaxChildren))
	}
	payloads, err = h.decorateSessionOwners(ctx, payloads)
	if err != nil {
		return contract.SessionsResponse{}, fmt.Errorf("api: decorate support snapshot session owners: %w", err)
	}
	return contract.SessionsResponse{Sessions: payloads}, nil
}
