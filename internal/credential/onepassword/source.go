// Package onepassword adapts the 1Password service account SDK to the credential service.
package onepassword

import (
	"context"
	"errors"
	"runtime"
	"strings"
	"sync/atomic"
	"time"

	sdk "github.com/1password/onepassword-sdk-go"
	"github.com/compozy/compozy/internal/credential"
	"github.com/compozy/compozy/internal/version"
)

const timeout = 20 * time.Second

type Source struct {
	client atomic.Pointer[sdk.Client]
}

var _ credential.Source = (*Source)(nil)

func New(ctx context.Context, token credential.Secret) (*Source, error) {
	if strings.TrimSpace(token.Reveal()) == "" {
		return nil, credential.ErrSourceRejected
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	client, err := sdk.NewClient(ctx, sdk.WithServiceAccountToken(token.Reveal()),
		sdk.WithIntegrationInfo("CompozyOS", version.Current().Version))
	if err != nil {
		return nil, sourceError(err)
	}
	return newSource(client), nil
}

func newSource(client *sdk.Client) *Source {
	s := &Source{}
	s.client.Store(client)
	return s
}

// Pin keeps one operation on its original client across replacement or disconnection.
func (s *Source) Pin() (credential.Source, func(), error) {
	client := s.client.Load()
	if client == nil {
		return nil, nil, credential.ErrSourceChanged
	}
	pin := newSource(client)
	return pin, pin.Close, nil
}

// The SDK releases its WASM handle in the finalizer of the last client reference.
func (s *Source) Close() {
	s.client.Store(nil)
}

func (s *Source) Check(ctx context.Context) (credential.SourceInfo, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	client := s.client.Load()
	if client == nil {
		return credential.SourceInfo{}, credential.ErrSourceChanged
	}
	defer runtime.KeepAlive(client)
	vaults, err := listVaults(ctx, client)
	if err != nil {
		return credential.SourceInfo{}, err
	}
	info := credential.SourceInfo{Vaults: make([]credential.Vault, 0, len(vaults))}
	for _, v := range vaults {
		info.Vaults = append(info.Vaults, credential.Vault{ID: v.ID, Name: v.Title, Items: int(v.ActiveItemCount)})
		detail, err := client.Vaults().Get(ctx, v.ID, sdk.VaultGetParams{Accessors: new(true)})
		if err != nil {
			// A read-only account can list items without permission to inspect the access list.
			if accessDenied(strings.ToLower(err.Error())) && ctx.Err() == nil {
				continue
			}
			return credential.SourceInfo{}, sourceError(err)
		}
		if brokerCanWrite(detail) {
			info.WritePermission = true
		}
	}
	return info, nil
}

// The SDK lists vault accessors without identifying the caller. Mixed grants cannot prove write access.
func brokerCanWrite(vault sdk.Vault) bool {
	const write = sdk.CreateItems | sdk.UpdateItems | sdk.DeleteItems | sdk.ArchiveItems
	granted := false
	for _, access := range vault.Access {
		if access.AccessorType != sdk.VaultAccessorTypeBroker || access.VaultUuid != vault.ID {
			continue
		}
		if access.Permissions&write == 0 {
			return false
		}
		granted = true
	}
	return granted
}

func listVaults(ctx context.Context, client *sdk.Client) ([]sdk.VaultOverview, error) {
	vaults, err := client.Vaults().List(ctx, sdk.VaultListParams{DecryptDetails: new(true)})
	if err != nil {
		return nil, sourceError(err)
	}
	if len(vaults) == 0 {
		return nil, credential.ErrSourceNoVault
	}
	return vaults, nil
}

func (s *Source) Items(ctx context.Context) ([]credential.Item, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	client := s.client.Load()
	if client == nil {
		return nil, credential.ErrSourceChanged
	}
	defer runtime.KeepAlive(client)
	vaults, err := listVaults(ctx, client)
	if err != nil {
		return nil, err
	}
	out := make([]credential.Item, 0)
	for _, vault := range vaults {
		items, err := listItems(ctx, client, vault)
		if err != nil {
			return nil, err
		}
		out = append(out, items...)
	}
	return out, nil
}

func listItems(ctx context.Context, client *sdk.Client, vault sdk.VaultOverview) ([]credential.Item, error) {
	items, err := client.Items().List(ctx, vault.ID)
	if err != nil {
		return nil, sourceError(err)
	}
	out := make([]credential.Item, 0, len(items))
	for _, item := range items {
		if item.State == sdk.ItemStateArchived {
			continue
		}
		if item.VaultID != vault.ID || !validID(vault.ID) || !validID(item.ID) {
			return nil, credential.ErrSourceUnavailable
		}
		out = append(out, credential.Item{
			VaultID: vault.ID, Vault: vault.Title, ItemID: item.ID, Item: item.Title,
			Ref: credential.Ref(scheme + vault.ID + "/" + item.ID),
		})
	}
	return out, nil
}

// The SDK returns plain errors for most failures. Never propagate the message or wrap the cause.
func sourceError(err error) error {
	if _, ok := errors.AsType[*sdk.RateLimitExceededError](err); ok {
		return credential.ErrSourceRateLimited
	}
	if _, ok := errors.AsType[*sdk.AuthExpiredError](err); ok {
		return credential.ErrSourceRejected
	}
	msg := strings.ToLower(err.Error())
	switch {
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		return credential.ErrSourceUnavailable
	case containsAny(msg, "rate limit", "too many requests"):
		return credential.ErrSourceRateLimited
	case accessDenied(msg), rejectedToken(msg),
		containsAny(
			msg,
			"unauthorized",
			"authentication failed",
			"invalid service account",
			"not authorized",
			"authentication was denied",
		):
		return credential.ErrSourceRejected
	case containsAny(msg, "more than one", "multiple matches"):
		return credential.ErrRefAmbiguous
	case missing(msg) && containsAny(msg, "field", "section"):
		return credential.ErrFieldNotFound
	case missing(msg) && containsAny(msg, "item", "vault"):
		return credential.ErrItemNotFound
	default:
		return credential.ErrSourceUnavailable
	}
}

func rejectedToken(msg string) bool {
	return strings.Contains(msg, "token") &&
		containsAny(msg, "invalid", "expired", "revoked", "malformed", "failed to decode", "failed to parse")
}

func missing(msg string) bool {
	return containsAny(
		msg,
		"not found",
		"could not find",
		"does not exist",
		"no matching",
		"isn't a",
		"cannot find",
		"couldn't find",
	)
}

func accessDenied(msg string) bool {
	return containsAny(
		msg,
		"permission denied",
		"forbidden",
		"insufficient permissions",
		"not allowed to",
		"does not have permission",
		"don't have permission",
		"doesn't have permission",
		"not authorized to view",
		"not authorized to list",
	)
}

func containsAny(message string, terms ...string) bool {
	for _, term := range terms {
		if strings.Contains(message, term) {
			return true
		}
	}
	return false
}
