package onepassword

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	sdk "github.com/1password/onepassword-sdk-go"
	"github.com/compozy/compozy/internal/credential"
)

type vaultAPI struct {
	sdk.VaultsAPI
	vaults          []sdk.VaultOverview
	access          []sdk.VaultAccess
	listErr, getErr error
}

func (v vaultAPI) List(ctx context.Context, params ...sdk.VaultListParams) ([]sdk.VaultOverview, error) {
	deadline, ok := ctx.Deadline()
	if !ok || time.Until(deadline) > 20*time.Second || len(params) != 1 || params[0].DecryptDetails == nil ||
		!*params[0].DecryptDetails {
		return nil, errors.New("missing deadline or vault names")
	}
	return v.vaults, v.listErr
}

func (v vaultAPI) Get(_ context.Context, id string, params sdk.VaultGetParams) (sdk.Vault, error) {
	if params.Accessors == nil || !*params.Accessors {
		return sdk.Vault{}, errors.New("missing accessors")
	}
	return sdk.Vault{ID: id, Access: v.access}, v.getErr
}

type itemAPI struct {
	sdk.ItemsAPI
	items []sdk.ItemOverview
	item  sdk.Item
	err   error
}

func (i *itemAPI) List(_ context.Context, vaultID string, _ ...sdk.ItemListFilter) ([]sdk.ItemOverview, error) {
	var items []sdk.ItemOverview
	for _, item := range i.items {
		if item.VaultID == vaultID {
			items = append(items, item)
		}
	}
	return items, i.err
}

func (i *itemAPI) Get(_ context.Context, vaultID, itemID string) (sdk.Item, error) {
	if vaultID != i.item.VaultID || itemID != i.item.ID {
		return sdk.Item{}, errors.New("item not found")
	}
	return i.item, i.err
}

type secretAPI struct {
	sdk.SecretsAPI
	refs   []string
	result string
	err    error
}

func (s *secretAPI) Resolve(ctx context.Context, ref string) (string, error) {
	s.refs = append(s.refs, ref)
	if _, ok := ctx.Deadline(); !ok {
		return "", errors.New("missing deadline")
	}
	return s.result, s.err
}

func sampleSource(t *testing.T) (*Source, *itemAPI, *secretAPI) {
	t.Helper()
	v := vaultAPI{vaults: []sdk.VaultOverview{
		{ID: "v1", Title: "Agents", ActiveItemCount: 1},
		{ID: "v2", Title: "Other", ActiveItemCount: 1},
	}, access: []sdk.VaultAccess{
		{VaultUuid: "v1", AccessorType: sdk.VaultAccessorTypeBroker, Permissions: sdk.UpdateItems | sdk.ReadItems},
	}}
	i := &itemAPI{
		items: []sdk.ItemOverview{
			{VaultID: "v1", ID: "i1", Title: "Prod DB", State: sdk.ItemStateActive},
			{VaultID: "v1", ID: "old", Title: "Prod DB", State: sdk.ItemStateArchived},
			{VaultID: "v2", ID: "i2", Title: "Prod DB", State: sdk.ItemStateActive},
		},
		item: sdk.Item{
			VaultID: "v1", ID: "i1", Title: "Prod DB", Notes: "private-canary",
			Sections: []sdk.ItemSection{{ID: "s1", Title: "Sign in"}},
			Fields: []sdk.ItemField{
				{
					ID:        "otp",
					Title:     "one-time password",
					SectionID: new("s1"),
					FieldType: sdk.ItemFieldTypeTOTP,
					Value:     "otpauth://private-canary",
				},
				{ID: "password", Title: "Password", FieldType: sdk.ItemFieldTypeConcealed, Value: "private-canary"},
				{ID: "username", Title: "User", FieldType: sdk.ItemFieldTypeText, Value: "private-canary"},
			},
		},
	}
	s := &secretAPI{}
	source := newSource(&sdk.Client{VaultsAPI: v, ItemsAPI: i, SecretsAPI: s})
	t.Cleanup(source.Close)
	return source, i, s
}

func TestSource(t *testing.T) {
	t.Parallel()

	t.Run("Should list every readable vault and active item and warn about writes", func(t *testing.T) {
		t.Parallel()
		source, _, _ := sampleSource(t)
		var reader credential.Source = source
		info, err := reader.Check(t.Context())
		if err != nil || !info.WritePermission || !slices.Equal(info.Vaults, []credential.Vault{
			{ID: "v1", Name: "Agents", Items: 1}, {ID: "v2", Name: "Other", Items: 1},
		}) {
			t.Fatal("unexpected vault information")
		}
		items, err := reader.Items(t.Context())
		if err != nil || len(items) != 2 || items[0].Ref != "op://v1/i1" || items[1].Ref != "op://v2/i2" {
			t.Fatal("incorrect active item list")
		}
	})

	t.Run("Should reject an empty token and an account without a vault", func(t *testing.T) {
		t.Parallel()
		if _, err := New(t.Context(), credential.Secret{}); !errors.Is(err, credential.ErrSourceRejected) {
			t.Fatal("accepted an empty token")
		}
		source := newSource(&sdk.Client{VaultsAPI: vaultAPI{}})
		defer source.Close()
		if _, err := source.Check(t.Context()); !errors.Is(err, credential.ErrSourceNoVault) {
			t.Fatal("accepted a token without a vault")
		}
	})

	t.Run("Should allow item readers without permission to inspect the access list", func(t *testing.T) {
		t.Parallel()
		source := newSource(&sdk.Client{VaultsAPI: vaultAPI{
			vaults: []sdk.VaultOverview{{ID: "v1", Title: "Agents"}}, getErr: errors.New("permission denied"),
		}})
		defer source.Close()
		info, err := source.Check(t.Context())
		if err != nil || len(info.Vaults) != 1 || info.WritePermission {
			t.Fatal("access list permissions prevented a read-only connection")
		}
	})

	t.Run("Should not attribute a different account's write grant to a reader", func(t *testing.T) {
		t.Parallel()
		source := newSource(&sdk.Client{VaultsAPI: vaultAPI{
			vaults: []sdk.VaultOverview{{ID: "v1", Title: "Agents"}},
			access: []sdk.VaultAccess{
				{VaultUuid: "v1", AccessorType: sdk.VaultAccessorTypeBroker, Permissions: sdk.ReadItems},
				{VaultUuid: "v1", AccessorType: sdk.VaultAccessorTypeBroker, Permissions: sdk.UpdateItems},
				{VaultUuid: "v1", AccessorType: sdk.VaultAccessorTypeGroup, Permissions: sdk.CreateItems},
			},
		}})
		defer source.Close()
		info, err := source.Check(t.Context())
		if err != nil || info.WritePermission {
			t.Fatal("mixed vault permissions do not identify the current account")
		}
	})

	t.Run("Should return only metadata for both labels and IDs before approval", func(t *testing.T) {
		t.Parallel()
		source, _, secrets := sampleSource(t)
		fields, err := source.Fields(t.Context(), "op://Agents/Prod DB")
		if err != nil || len(fields) != 3 || fields[1].Kind != "concealed" || fields[2].Kind != "text" {
			t.Fatal("unexpected field list")
		}
		want := credential.Field{ID: credential.FieldID{VaultID: "v1", ItemID: "i1", SectionID: "s1", FieldID: "otp"},
			Vault: "Agents", Item: "Prod DB", Label: "one-time password", Kind: "one_time_code"}
		for _, ref := range []credential.Ref{"op://agents/Prod DB/Sign in/one-time password", "op://v1/i1/s1/otp?attribute=otp", "op://v1/i1/otp"} {
			field, err := source.Describe(t.Context(), ref)
			if err != nil || field != want || fields[0] != want {
				t.Fatal("metadata did not identify the same field")
			}
		}
		raw, err := json.Marshal(fields)
		if err != nil || strings.Contains(string(raw), "private-canary") || len(secrets.refs) != 0 {
			t.Fatal("field discovery exposed or resolved a value")
		}
	})

	t.Run("Should reject ambiguous names and use an exact ID to select one item", func(t *testing.T) {
		t.Parallel()
		source, items, _ := sampleSource(t)
		items.items = append(
			items.items,
			sdk.ItemOverview{ID: "duplicate", VaultID: "v1", Title: "PROD DB", State: sdk.ItemStateActive},
		)
		if _, err := source.Describe(
			t.Context(),
			"op://Agents/Prod DB/password",
		); !errors.Is(
			err,
			credential.ErrRefAmbiguous,
		) {
			t.Fatal("selected an ambiguous item")
		}
		if _, err := source.Describe(t.Context(), "op://v1/i1/password"); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("Should reject invalid references and identify missing items and fields", func(t *testing.T) {
		t.Parallel()
		source, _, secrets := sampleSource(t)
		for ref, want := range map[credential.Ref]error{
			"vault:credentials/invalid":                    credential.ErrRefInvalid,
			"op://v1/i1":                                   credential.ErrRefInvalid,
			"op://v1//otp":                                 credential.ErrRefInvalid,
			"op://v1/i1/otp?attribute=value":               credential.ErrRefInvalid,
			"op://v1/i1/otp?attribute=otp&attribute=value": credential.ErrRefInvalid,
			"op://v1/i1/password?attribute=otp":            credential.ErrRefInvalid,
			"op://v1/Prod/password":                        credential.ErrItemNotFound,
			"op://v1/i1/missing/otp":                       credential.ErrFieldNotFound,
			"op://v1/i1/missing":                           credential.ErrFieldNotFound,
		} {
			if _, err := source.Describe(t.Context(), ref); !errors.Is(err, want) {
				t.Errorf("incorrect failure for %q", ref)
			}
		}
		if len(secrets.refs) != 0 {
			t.Fatal("resolved a value during discovery")
		}
	})

	t.Run("Should resolve IDs afresh and always request the code for an OTP field", func(t *testing.T) {
		t.Parallel()
		source, items, secrets := sampleSource(t)
		id := credential.FieldID{VaultID: "v1", ItemID: "i1", FieldID: "password"}
		secrets.result = "private-canary"
		value, err := source.Read(t.Context(), id)
		if err != nil || value.Reveal() != secrets.result || fmt.Sprint(value) != "[REDACTED]" {
			t.Fatal("incorrect password delivery")
		}
		id.FieldID = "otp"
		id.SectionID = "s1"
		for _, result := range []string{"111111", "222222"} {
			secrets.result = result
			value, err = source.Read(t.Context(), id)
			if err != nil || value.Reveal() != result {
				t.Fatal("missing fresh code")
			}
		}
		if !slices.Equal(
			secrets.refs,
			[]string{"op://v1/i1/password", "op://v1/i1/s1/otp?attribute=otp", "op://v1/i1/s1/otp?attribute=otp"},
		) {
			t.Fatal("unexpected resolution targets")
		}
		secrets.result = "otpauth://private-canary"
		if value, err := source.Read(t.Context(), id); err == nil || value.Reveal() != "" {
			t.Fatal("returned a setup key")
		}
		items.item.Fields = nil
		if _, err := source.Read(t.Context(), id); !errors.Is(err, credential.ErrFieldNotFound) {
			t.Fatal("resolved a removed field")
		}
		id.FieldID = "otp?attribute=value"
		if _, err := source.Read(t.Context(), id); !errors.Is(err, credential.ErrRefInvalid) {
			t.Fatal("accepted a query in a field ID")
		}
	})

	t.Run("Should withhold changed fields and oversized values", func(t *testing.T) {
		t.Parallel()
		source, _, secrets := sampleSource(t)
		id := credential.FieldID{VaultID: "v1", ItemID: "i1", FieldID: "password"}
		secrets.result = "changed-canary"
		if value, err := source.Read(
			t.Context(),
			id,
		); !errors.Is(err, credential.ErrSourceUnavailable) ||
			value.Reveal() != "" {
			t.Fatal("a changed field passed the read boundary")
		}
		secrets.result = strings.Repeat("x", 8193)
		if value, err := source.Read(
			t.Context(),
			id,
		); !errors.Is(err, credential.ErrValueTooLarge) ||
			value.Reveal() != "" {
			t.Fatal("an oversized value passed the read boundary")
		}
	})

	t.Run("Should keep a retired client available only through an existing pin", func(t *testing.T) {
		t.Parallel()
		source, _, _ := sampleSource(t)
		pin, release, err := source.Pin()
		if err != nil {
			t.Fatal(err)
		}
		defer release()
		source.Close()
		if _, _, err := source.Pin(); !errors.Is(err, credential.ErrSourceChanged) {
			t.Fatal("pinned a retired client")
		}
		if _, err := pin.Check(t.Context()); err != nil {
			t.Fatal("retired a client before release")
		}
		release()
		if _, err := pin.Items(t.Context()); !errors.Is(err, credential.ErrSourceChanged) {
			t.Fatal("released pin retained access")
		}
	})
}

func TestSourceErrors(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		cause error
		want  *credential.Error
	}{
		{"Should recognize an expired account", &sdk.AuthExpiredError{}, credential.ErrSourceRejected},
		{"Should recognize a malformed token", errors.New("failed to decode service account token"), credential.ErrSourceRejected},
		{"Should recognize a revoked token", errors.New("service account token has been revoked"), credential.ErrSourceRejected},
		{"Should stop at a rate limit", &sdk.RateLimitExceededError{}, credential.ErrSourceRateLimited},
		{"Should identify a missing item", errors.New("item not found"), credential.ErrItemNotFound},
		{"Should identify a missing field", errors.New("could not find field"), credential.ErrFieldNotFound},
		{"Should map a timeout", context.DeadlineExceeded, credential.ErrSourceUnavailable},
		{"Should hide an unknown failure", errors.New("private-canary"), credential.ErrSourceUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			source, _, secrets := sampleSource(t)
			secrets.err = fmt.Errorf("private-canary: %w", tc.cause)
			value, err := source.Read(t.Context(), credential.FieldID{VaultID: "v1", ItemID: "i1", FieldID: "password"})
			if !errors.Is(err, tc.want) || err.Error() != tc.want.Code || value.Reveal() != "" ||
				len(secrets.refs) != 1 {
				t.Fatal("incorrect public error, value disclosure or retry")
			}
		})
	}
}
