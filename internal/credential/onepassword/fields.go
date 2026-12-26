package onepassword

import (
	"context"
	"regexp"
	"runtime"
	"slices"
	"strings"

	sdk "github.com/1password/onepassword-sdk-go"
	"github.com/compozy/compozy/internal/credential"
)

const (
	codeKind      = "one_time_code"
	scheme        = "op://"
	maxValueBytes = 8 << 10
)

var namePattern = regexp.MustCompile(`^[a-zA-Z0-9_. -]+$`)
var idPattern = regexp.MustCompile(`^[a-zA-Z0-9_.-]+$`)

func validID(id string) bool {
	return id != "." && id != ".." && idPattern.MatchString(id)
}

func parseRef(ref credential.Ref, itemOnly bool) ([]string, bool, error) {
	path, ok := strings.CutPrefix(string(ref), scheme)
	if !ok {
		return nil, false, credential.ErrRefInvalid
	}
	path, attr, query := strings.Cut(path, "?")
	if query && (itemOnly || attr != "attribute=otp") {
		return nil, false, credential.ErrRefInvalid
	}
	parts := strings.Split(path, "/")
	if (itemOnly && len(parts) != 2) || (!itemOnly && len(parts) != 3 && len(parts) != 4) {
		return nil, false, credential.ErrRefInvalid
	}
	for _, part := range parts {
		if strings.TrimSpace(part) == "" || part == "." || part == ".." || !namePattern.MatchString(part) {
			return nil, false, credential.ErrRefInvalid
		}
	}
	return parts, query, nil
}

func selectOne[T any](key string, choices []T, identify func(T) (string, string), absent *credential.Error) (T, error) {
	var zero T
	var nearby []string
	var matches, ids []T
	for _, c := range choices {
		id, name := identify(c)
		switch {
		case id == key:
			ids = append(ids, c)
		case strings.EqualFold(name, key):
			matches = append(matches, c)
		case len(nearby) < 5 && strings.Contains(strings.ToLower(name), strings.ToLower(key)):
			nearby = append(nearby, name)
		}
	}
	if len(ids) > 0 {
		matches = ids
	}
	switch len(matches) {
	case 0:
		if len(nearby) > 0 {
			return zero, absent.With(map[string]any{"suggestions": nearby})
		}
		return zero, absent
	case 1:
		return matches[0], nil
	default:
		return zero, credential.ErrRefAmbiguous
	}
}

func lookup(ctx context.Context, client *sdk.Client, parts []string) (sdk.Item, string, error) {
	vaults, err := listVaults(ctx, client)
	if err != nil {
		return sdk.Item{}, "", err
	}
	vault, err := selectOne(
		parts[0],
		vaults,
		func(v sdk.VaultOverview) (string, string) { return v.ID, v.Title },
		credential.ErrItemNotFound,
	)
	if err != nil {
		return sdk.Item{}, "", err
	}
	items, err := listItems(ctx, client, vault)
	if err != nil {
		return sdk.Item{}, "", err
	}
	selected, err := selectOne(
		parts[1],
		items,
		func(i credential.Item) (string, string) { return i.ItemID, i.Item },
		credential.ErrItemNotFound,
	)
	if err != nil {
		return sdk.Item{}, "", err
	}
	item, err := getItem(ctx, client, vault.ID, selected.ItemID)
	return item, vault.Title, err
}

func getItem(ctx context.Context, client *sdk.Client, vaultID, itemID string) (sdk.Item, error) {
	item, err := client.Items().Get(ctx, vaultID, itemID)
	if err != nil {
		return sdk.Item{}, sourceError(err)
	}
	if item.ID != itemID || item.VaultID != vaultID {
		return sdk.Item{}, credential.ErrItemNotFound
	}
	return item, nil
}

func fieldID(item sdk.Item, f sdk.ItemField) credential.FieldID {
	id := credential.FieldID{VaultID: item.VaultID, ItemID: item.ID, FieldID: f.ID}
	if f.SectionID != nil {
		id.SectionID = *f.SectionID
	}
	return id
}

func metadata(item sdk.Item, vaultName string) []credential.Field {
	fields := make([]credential.Field, 0, len(item.Fields))
	for _, f := range item.Fields {
		id := fieldID(item, f)
		if !validID(id.FieldID) || (id.SectionID != "" && !validID(id.SectionID)) {
			continue
		}
		kind := "text"
		switch f.FieldType {
		case sdk.ItemFieldTypeTOTP:
			kind = codeKind
		case sdk.ItemFieldTypeConcealed, sdk.ItemFieldTypeCreditCardNumber, sdk.ItemFieldTypeSSHKey:
			kind = "concealed"
		case sdk.ItemFieldTypeUnsupported:
			continue
		}
		fields = append(
			fields,
			credential.Field{ID: id, Vault: vaultName, Item: item.Title, Label: f.Title, Kind: kind},
		)
	}
	return fields
}

func (s *Source) Fields(ctx context.Context, ref credential.Ref) ([]credential.Field, error) {
	parts, _, err := parseRef(ref, true)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	client := s.client.Load()
	if client == nil {
		return nil, credential.ErrSourceChanged
	}
	defer runtime.KeepAlive(client)
	item, vault, err := lookup(ctx, client, parts)
	if err != nil {
		return nil, err
	}
	return metadata(item, vault), nil
}

func (s *Source) Describe(ctx context.Context, ref credential.Ref) (credential.Field, error) {
	parts, otp, err := parseRef(ref, false)
	if err != nil {
		return credential.Field{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	client := s.client.Load()
	if client == nil {
		return credential.Field{}, credential.ErrSourceChanged
	}
	defer runtime.KeepAlive(client)
	item, vault, err := lookup(ctx, client, parts)
	if err != nil {
		return credential.Field{}, err
	}
	fields := metadata(item, vault)
	if len(parts) == 4 {
		section, err := selectOne(
			parts[2],
			item.Sections,
			func(s sdk.ItemSection) (string, string) { return s.ID, s.Title },
			credential.ErrFieldNotFound,
		)
		if err != nil {
			return credential.Field{}, err
		}
		fields = slices.DeleteFunc(fields, func(f credential.Field) bool { return f.ID.SectionID != section.ID })
	}
	result, err := selectOne(
		parts[len(parts)-1],
		fields,
		func(f credential.Field) (string, string) { return f.ID.FieldID, f.Label },
		credential.ErrFieldNotFound,
	)
	if err != nil {
		return credential.Field{}, err
	}
	if otp && result.Kind != codeKind {
		return credential.Field{}, credential.ErrRefInvalid
	}
	return result, nil
}

func (s *Source) Read(ctx context.Context, id credential.FieldID) (credential.Secret, error) {
	if !validID(id.VaultID) || !validID(id.ItemID) || !validID(id.FieldID) ||
		(id.SectionID != "" && !validID(id.SectionID)) {
		return credential.Secret{}, credential.ErrRefInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	client := s.client.Load()
	if client == nil {
		return credential.Secret{}, credential.ErrSourceChanged
	}
	defer runtime.KeepAlive(client)
	// FieldID carries no kind. Recheck the current field even after a restart or a type change.
	item, err := getItem(ctx, client, id.VaultID, id.ItemID)
	if err != nil {
		return credential.Secret{}, err
	}
	var selected *sdk.ItemField
	for i, field := range item.Fields {
		if fieldID(item, field) != id || field.FieldType == sdk.ItemFieldTypeUnsupported {
			continue
		}
		if selected != nil {
			return credential.Secret{}, credential.ErrRefAmbiguous
		}
		selected = &item.Fields[i]
	}
	if selected == nil {
		return credential.Secret{}, credential.ErrFieldNotFound
	}
	return resolve(ctx, client, id, *selected)
}

func resolve(
	ctx context.Context,
	client *sdk.Client,
	id credential.FieldID,
	field sdk.ItemField,
) (credential.Secret, error) {
	ref := scheme + id.VaultID + "/" + id.ItemID + "/"
	if id.SectionID != "" {
		ref += id.SectionID + "/"
	}
	ref += id.FieldID
	otp := field.FieldType == sdk.ItemFieldTypeTOTP
	if otp {
		ref += "?attribute=otp"
	}
	value, err := client.Secrets().Resolve(ctx, ref)
	if err != nil {
		return credential.Secret{}, sourceError(err)
	}
	if len(value) > maxValueBytes {
		return credential.Secret{}, credential.ErrValueTooLarge
	}
	// A concurrent edit can change the field type between Get and Resolve.
	if (!otp && value != field.Value) || (otp && (value == field.Value || value == "")) {
		return credential.Secret{}, credential.ErrSourceUnavailable
	}
	const setupScheme = "otpauth:"
	trimmed := strings.TrimSpace(value)
	if len(trimmed) >= len(setupScheme) && strings.EqualFold(trimmed[:len(setupScheme)], setupScheme) {
		return credential.Secret{}, credential.ErrFieldNotFound
	}
	return credential.NewSecret(value), nil
}
