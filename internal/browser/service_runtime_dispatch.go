package browser

import (
	"context"
	"errors"
	"time"

	"github.com/compozy/compozy/internal/browser/importer"
)

type RuntimeImportRequest struct {
	Source          string `json:"source"`
	SourceProfile   string `json:"source_profile"`
	HostFilter      string `json:"host_filter,omitempty"`
	Confirm         bool   `json:"confirm,omitempty"`
	ImportConsentID string `json:"import_consent_id,omitempty"`
}

func (m *Manager) executeRuntime(ctx context.Context, a Actor, op, id string, raw []byte) (any, error) {
	switch op {
	case opRelayTicket:
		return m.relayTicket(ctx, a, raw)
	case opRuntime:
		return m.switchRuntimeResult(ctx, a, id, raw)
	case opProfiles:
		if err := decodeInput(raw, &struct{}{}); err != nil {
			return nil, err
		}
		rows, err := m.ListProfiles(ctx, a)
		if err != nil {
			return nil, err
		}
		return map[string]any{"profiles": rows}, nil
	case opProfileCreate:
		var req CreateProfileRequest
		if err := decodeInput(raw, &req); err != nil {
			return nil, err
		}
		return m.CreateProfile(ctx, a, req)
	case opProfileDelete, opProfileClear:
		if err := decodeInput(raw, &struct{}{}); err != nil {
			return nil, err
		}
		remove := op == opProfileDelete
		if err := m.clearRuntimeProfile(ctx, a, id, remove); err != nil {
			return nil, err
		}
		return map[string]any{"id": id, "deleted": remove, "cleared": true}, nil
	case opImportSources:
		if err := decodeInput(raw, &struct{}{}); err != nil {
			return nil, err
		}
		sources, err := m.importSources(ctx, a)
		return map[string]any{"sources": sources}, err
	case opProfileImport, opCookieBatch:
		var r RuntimeImportRequest
		if err := decodeInput(raw, &r); err != nil {
			return nil, err
		}
		if op == opCookieBatch && (r.Confirm || r.ImportConsentID == "") {
			return nil, invalidAction()
		}
		return m.importSelection(ctx, a, id, r)
	default:
		return nil, invalidAction()
	}
}

func importError(err error) error {
	if err == nil {
		return nil
	}
	code, ok := errors.AsType[importer.ErrorCode](err)
	if !ok {
		return err
	}
	switch code {
	case importer.ErrInvalidConsent,
		importer.ErrInvalidDestination,
		importer.ErrInvalidFilter,
		importer.ErrInvalidSource:
		return invalidAction()
	case importer.ErrUnavailable:
		return failure(ErrorCodeImportUnavailable, "Cookie import is unavailable on this host.")
	default:
		return failure(ErrorCode(code), "The browser cannot import this selection.")
	}
}

func (m *Manager) importAuthority(ctx context.Context, a Actor) (importer.Authority, error) {
	var auth importer.Authority
	cfg := m.cfg.Runtime
	remote := cfg.Remote != nil && cfg.Remote(ctx)
	if remote && !a.IsOperator {
		return auth, importError(importer.ErrAdminRequired)
	}
	if err := profileOperator(a); err != nil {
		return auth, err
	}
	if cfg.Importer == nil {
		return auth, importError(importer.ErrDisabled)
	}
	return importer.Authority{OperatorID: a.OwnerKey(), Operator: true, Remote: remote, Admin: a.IsOperator}, nil
}

func (m *Manager) importSources(ctx context.Context, a Actor) ([]importer.Source, error) {
	if err := m.authorizeProfile(ctx, a); err != nil {
		return nil, err
	}
	auth, err := m.importAuthority(ctx, a)
	if err != nil {
		return nil, err
	}
	sources, err := m.cfg.Runtime.Importer.Sources(ctx, auth)
	return sources, importError(err)
}

func (m *Manager) ListImportSources(ctx context.Context, a Actor) ([]CookieImportSource, error) {
	sources, err := m.importSources(ctx, a)
	if err != nil {
		return nil, err
	}
	var out []CookieImportSource
	for _, src := range sources {
		for _, p := range src.Profiles {
			out = append(out, CookieImportSource{Browser: src.ID, Profile: p.ID, Availability: string(src.Status)})
		}
		if len(src.Profiles) == 0 {
			out = append(out, CookieImportSource{Browser: src.ID, Availability: string(src.Status)})
		}
	}
	return out, nil
}

func (m *Manager) importSelection(ctx context.Context, a Actor, id string, r RuntimeImportRequest) (any, error) {
	auth, err := m.importAuthority(ctx, a)
	if err != nil {
		return nil, err
	}
	if r.Confirm == (r.ImportConsentID != "") || id == "" {
		return nil, invalidAction()
	}
	if id == profileIncognito {
		return nil, importError(importer.ErrIncognito)
	}
	cfg := m.cfg.Runtime
	s := cfg.state
	if err := s.gate.RLock(ctx); err != nil {
		return nil, err
	}
	defer s.gate.RUnlock()
	if err := m.runtimeAccess(ctx, a); err != nil {
		return nil, err
	}
	if cfg.Purges == nil {
		return nil, denied()
	}
	if _, err = s.profiles.OpenProfile(ctx, a, OpenRequest{BrowserProfile: id}); err != nil {
		return nil, err
	}
	computer := "local"
	if auth.Remote {
		computer = "remote:" + auth.OperatorID
	}
	selection := importer.Selection{
		Source:        r.Source,
		SourceProfile: r.SourceProfile,
		HostFilter:    r.HostFilter,
		Destination: importer.Destination{
			ComputerID:     computer,
			ProfileID:      a.ProfileID,
			BrowserProfile: id,
		},
	}
	if r.Confirm {
		token, expires, err := cfg.Importer.Consent(ctx, auth, selection)
		if err != nil {
			return nil, importError(err)
		}
		return map[string]string{
			fieldImportConsentID: token,
			"expires_at":         expires.UTC().Format(time.RFC3339Nano),
		}, nil
	}
	result, err := cfg.Importer.Import(ctx, auth, selection, r.ImportConsentID)
	return result, importError(err)
}

func (m *Manager) ImportProfileCookies(
	ctx context.Context,
	a Actor,
	id string,
	r ImportCookiesRequest,
) (CookieImportReport, error) {
	value, err := m.importSelection(
		ctx,
		a,
		id,
		RuntimeImportRequest{
			Source:          r.Source.Browser,
			SourceProfile:   r.Source.Profile,
			HostFilter:      r.HostFilter,
			ImportConsentID: r.ImportConsentID,
		},
	)
	if err != nil {
		return CookieImportReport{}, err
	}
	result, ok := value.(importer.Result)
	if !ok {
		return CookieImportReport{}, invalidAction()
	}
	return CookieImportReport{
		ImportedCount: result.ImportedCount,
		SkippedCount:  result.SkippedCount,
		SkippedHosts:  result.SkippedHosts,
	}, nil
}

func (m *Manager) switchRuntimeResult(ctx context.Context, a Actor, id string, raw []byte) (any, error) {
	var req SwitchRuntimeRequest
	if err := decodeInput(raw, &req); err != nil {
		return nil, err
	}
	result, err := m.SwitchRuntime(ctx, a, id, req)
	if err != nil {
		return nil, err
	}
	tab, err := m.Get(ctx, a, id)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		fieldTabID:      id,
		"control":       tab.Control,
		"runtime":       result.Runtime,
		"migrated_tabs": result.MigratedTabs,
		"warnings":      result.Warnings,
	}, nil
}
