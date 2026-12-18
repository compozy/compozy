package daemon

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/browser"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
	"github.com/compozy/compozy/internal/vault"
)

type browserVault struct {
	db    extensionDBSource
	state *bootState
}

func browserVaultDenied() error {
	return &browser.Error{
		Code:    browser.ErrorCodeSecretOriginMismatch,
		Message: "The browser policy does not permit this origin.",
	}
}
func browserVaultMissing() error {
	return &browser.Error{Code: browser.ErrorCodeVaultSecretNotFound, Message: "The browser secret does not exist."}
}

func browserVaultRef(ref string) bool {
	name, ok := strings.CutPrefix(ref, "vault:browser/")
	return ok && !strings.Contains(name, "/") && ref == strings.TrimSpace(ref) && vault.ValidateSecretRef(ref) == nil
}

func browserVaultPolicy(row sqlcgen.VaultBrowserPolicy) (browser.VaultBrowserPolicy, error) {
	p := browser.VaultBrowserPolicy{ProfileID: row.ProfileID, WorkspaceID: row.WorkspaceID}
	p.Ref = row.Ref
	if err := json.Unmarshal([]byte(row.AllowedOriginsJson), &p.AllowedOrigins); err != nil {
		return browser.VaultBrowserPolicy{}, browserVaultDenied()
	}
	return p, nil
}

func (v browserVault) BrowserPolicy(
	ctx context.Context,
	profile, workspace, ref string,
) (browser.VaultBrowserPolicy, bool, error) {
	var empty browser.VaultBrowserPolicy
	if !browserVaultRef(ref) || profile == "" || workspace == "" || v.state.providerVault == nil {
		return empty, false, browserVaultDenied()
	}
	if _, err := v.state.providerVault.GetMetadata(ctx, ref); err != nil {
		if errors.Is(err, vault.ErrSecretNotFound) {
			return empty, false, nil
		}
		return empty, false, err
	}
	row, err := sqlcgen.New(v.db.ReadDB()).
		GetVaultBrowserPolicy(ctx, sqlcgen.GetVaultBrowserPolicyParams{ProfileID: profile, WorkspaceID: workspace, Ref: ref})
	if errors.Is(err, sql.ErrNoRows) {
		return empty, true, nil
	}
	if err != nil {
		return empty, false, err
	}
	p, err := browserVaultPolicy(row)
	return p, true, err
}

func (v browserVault) list(ctx context.Context, a browser.Actor) ([]browser.VaultBrowserPolicy, error) {
	rows, err := sqlcgen.New(v.db.ReadDB()).
		ListVaultBrowserPolicies(ctx, sqlcgen.ListVaultBrowserPoliciesParams{ProfileID: a.ProfileID, WorkspaceID: a.WorkspaceID})
	if err != nil {
		return nil, err
	}
	out := make([]browser.VaultBrowserPolicy, 0, len(rows))
	for _, row := range rows {
		p, err := browserVaultPolicy(row)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, nil
}

func (v browserVault) SaveBrowserPolicy(ctx context.Context, p browser.VaultBrowserPolicy) error {
	if !browserVaultRef(p.Ref) {
		return browserVaultDenied()
	}
	origins, err := json.Marshal(p.AllowedOrigins)
	if err != nil {
		return err
	}
	return store.ExecuteWrite(ctx, v.db.DB(), func(ctx context.Context, tx *store.WriteTx) error {
		q := sqlcgen.New(tx)
		if _, err := q.GetVaultSecret(ctx, p.Ref); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return browserVaultMissing()
			}
			return err
		}
		now := time.Now().UnixMilli()
		return q.UpsertVaultBrowserPolicy(ctx, sqlcgen.UpsertVaultBrowserPolicyParams{
			ProfileID:          p.ProfileID,
			WorkspaceID:        p.WorkspaceID,
			Ref:                p.Ref,
			AllowedOriginsJson: string(origins),
			CreatedAt:          now,
			UpdatedAt:          now,
		})
	})
}

func (v browserVault) RemoveBrowserPolicy(ctx context.Context, profile, workspace, ref string) error {
	return store.ExecuteWrite(ctx, v.db.DB(), func(ctx context.Context, tx *store.WriteTx) error {
		_, err := sqlcgen.New(tx).
			DeleteVaultBrowserPolicy(ctx, sqlcgen.DeleteVaultBrowserPolicyParams{ProfileID: profile, WorkspaceID: workspace, Ref: ref})
		return err
	})
}

func (v browserVault) ReadBrowserSecret(ctx context.Context, a browser.Actor, ref, origin string) ([]byte, error) {
	if origin == "" || a.Kind == browser.ActorApp {
		return nil, browserVaultDenied()
	}
	return v.resolve(ctx, a.ProfileID, a.WorkspaceID, ref, origin)
}

// Restore only rebuilds the redaction set. It never inserts a value.
func (v browserVault) restore(ctx context.Context, key browser.ProcessKey, ref string) ([]byte, error) {
	if key.BrowserProfile == "incognito" {
		return nil, browserVaultDenied()
	}
	return v.resolve(ctx, key.ProfileID, key.WorkspaceID, ref, "")
}

func (v browserVault) resolve(ctx context.Context, profile, workspace, ref, origin string) ([]byte, error) {
	if !browserVaultRef(ref) || profile == "" || workspace == "" || v.state.providerVault == nil {
		return nil, browserVaultDenied()
	}
	allowed := v.state.cfg.Browser.VaultAllowedOrigins
	if origin != "" && len(allowed) > 0 && !slices.Contains(allowed, origin) {
		return nil, browserVaultDenied()
	}
	// Prevent policy revocation or secret replacement between the final check
	// and the Vault service's read from its separate SQLite reader.
	var value string
	err := store.ExecuteWrite(ctx, v.db.DB(), func(ctx context.Context, tx *store.WriteTx) error {
		row, err := sqlcgen.New(tx).
			GetVaultBrowserPolicy(ctx, sqlcgen.GetVaultBrowserPolicyParams{ProfileID: profile, WorkspaceID: workspace, Ref: ref})
		if err != nil {
			return browserVaultDenied()
		}
		policy, err := browserVaultPolicy(row)
		if err != nil || len(policy.AllowedOrigins) == 0 ||
			origin != "" && !slices.Contains(policy.AllowedOrigins, origin) {
			return browserVaultDenied()
		}
		value, err = v.state.providerVault.ResolveRef(ctx, ref)
		if errors.Is(err, vault.ErrSecretNotFound) {
			return browserVaultMissing()
		}
		if err != nil {
			return browserVaultDenied()
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return []byte(value), nil
}
