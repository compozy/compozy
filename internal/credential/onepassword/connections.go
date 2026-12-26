package onepassword

import (
	"context"
	"crypto/subtle"
	"encoding/json/v2"
	"log/slog"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/credential"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
)

type storedVault struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Items int    `json:"items"`
}

func encodeVaults(vaults []credential.Vault) (string, error) {
	rows := make([]storedVault, len(vaults))
	for i, v := range vaults {
		rows[i] = storedVault(v)
	}
	data, err := json.Marshal(rows)
	return string(data), err
}

func connection(row globaldb.CredentialSource) (credential.Connection, error) {
	if row.SourceID == "" {
		return credential.Connection{}, nil
	}
	var rows []storedVault
	if err := json.Unmarshal([]byte(row.VaultsJSON), &rows); err != nil {
		return credential.Connection{}, credential.ErrSourceUnavailable
	}
	out := credential.Connection{
		Revision:      row.SourceID,
		ConnectedAt:   row.ConnectedAt,
		CheckedAt:     row.CheckedAt,
		LastErrorCode: row.LastErrorCode,
	}
	for _, v := range rows {
		out.Vaults = append(out.Vaults, credential.Vault(v))
	}
	return out, nil
}

func (m *Manager) Status(ctx context.Context, profile string) (credential.Connection, error) {
	row, _, err := m.db.CredentialSource(ctx, profile)
	if err != nil {
		return credential.Connection{}, credential.ErrSourceUnavailable
	}
	return connection(row)
}

func logCheck(ctx context.Context, profile string, start time.Time, err error) {
	code := ""
	if err != nil {
		code = credential.ErrorCode(err)
	}
	slog.InfoContext(
		ctx,
		"credential.source.checked",
		"profile_id",
		profile,
		"error_code",
		code,
		"duration_ms",
		time.Since(start).Milliseconds(),
	)
}

func checkVaults(ctx context.Context, source credential.Source) (credential.SourceInfo, error) {
	info, err := source.Check(ctx)
	if err == nil && len(info.Vaults) == 0 {
		err = credential.ErrSourceNoVault
	}
	return info, err
}

func (m *Manager) Check(ctx context.Context, profile string) (out credential.Connection, err error) {
	start := time.Now()
	defer func() { logCheck(ctx, profile, start, err) }()
	row, generation, err := m.db.CredentialSource(ctx, profile)
	if err != nil {
		return out, credential.ErrSourceUnavailable
	}
	if row.SourceID == "" {
		return out, credential.ErrSourceMissing
	}
	source, release, checkErr := m.Acquire(ctx, profile, row.SourceID)
	var info credential.SourceInfo
	if checkErr == nil {
		defer release()
		info, checkErr = checkVaults(ctx, source)
	}
	row.CheckedAt = time.Now().UTC().Truncate(time.Second)
	row.LastErrorCode = ""
	if checkErr != nil {
		row.LastErrorCode = credential.ErrorCode(checkErr)
	} else {
		row.VaultsJSON, err = encodeVaults(info.Vaults)
		if err != nil {
			return out, credential.ErrSourceUnavailable
		}
	}
	_, err = m.db.ChangeCredentialSource(ctx, globaldb.CredentialSourceChange{
		ProfileID: profile, Generation: generation, ExpectedSourceID: row.SourceID, Source: &row,
	})
	if err != nil {
		return out, err
	}
	if checkErr != nil {
		return out, checkErr
	}
	return connection(row)
}

func (m *Manager) verifyReset(ctx context.Context, old globaldb.CredentialSource, token credential.Secret) error {
	if old.SourceID == "" {
		return credential.ErrSourceMissing
	}
	current, err := m.vault.ResolveCredentialToken(ctx, old.ProfileID)
	if err != nil {
		return credential.ErrSourceUnavailable
	}
	if subtle.ConstantTimeCompare([]byte(current), []byte(token.Reveal())) != 1 {
		return credential.ErrSourceRejected
	}
	return nil
}

func (m *Manager) Connect(
	ctx context.Context,
	profile string,
	token credential.Secret,
	reset bool,
) (out credential.Connection, changes []credential.Change, err error) {
	start := time.Now()
	defer func() { logCheck(ctx, profile, start, err) }()
	old, generation, err := m.db.CredentialSource(ctx, profile)
	if err != nil {
		return out, nil, credential.ErrSourceUnavailable
	}
	if strings.TrimSpace(token.Reveal()) == "" {
		return out, nil, credential.ErrSourceRejected
	}
	if reset {
		if err := m.verifyReset(ctx, old, token); err != nil {
			return out, nil, err
		}
	}
	probe, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	client, err := m.open(probe, token)
	if err != nil {
		return out, nil, err
	}
	defer func() {
		if err != nil {
			client.Close()
		}
	}()
	info, err := checkVaults(probe, client)
	if err != nil {
		return out, nil, err
	}
	items, err := client.Items(probe)
	if err != nil {
		return out, nil, err
	}
	vaults, err := encodeVaults(info.Vaults)
	if err != nil {
		return out, nil, credential.ErrSourceUnavailable
	}
	now := time.Now().UTC().Truncate(time.Second)
	row := globaldb.CredentialSource{
		ProfileID:   profile,
		SourceID:    credential.NewSourceID(),
		VaultsJSON:  vaults,
		ConnectedAt: now,
		CheckedAt:   now,
	}
	in := globaldb.CredentialSourceChange{
		ProfileID:        profile,
		Generation:       generation,
		ExpectedSourceID: old.SourceID,
		AuthorityID:      credential.NewAuthorityID(),
		Source:           &row,
		Reset:            reset,
		Keep:             keepItems(items),
	}
	changes, err = m.commit(ctx, in, client, token)
	if err != nil {
		return out, nil, err
	}
	return credential.Connection{
		Revision:    row.SourceID,
		SourceInfo:  info,
		ConnectedAt: now,
		CheckedAt:   now,
	}, changes, nil
}

func keepItems(items []credential.Item) func(credential.FieldID) bool {
	type itemID struct{ vault, item string }
	keep := make(map[itemID]bool, len(items))
	for _, item := range items {
		keep[itemID{item.VaultID, item.ItemID}] = true
	}
	return func(id credential.FieldID) bool { return keep[itemID{id.VaultID, id.ItemID}] }
}

func (m *Manager) Disconnect(ctx context.Context, profile string) ([]credential.Change, error) {
	old, generation, err := m.db.CredentialSource(ctx, profile)
	if err != nil {
		return nil, credential.ErrSourceUnavailable
	}
	return m.commit(
		ctx,
		globaldb.CredentialSourceChange{ProfileID: profile, ExpectedSourceID: old.SourceID, Generation: generation},
		nil,
		credential.Secret{},
	)
}

func (m *Manager) commit(
	ctx context.Context,
	in globaldb.CredentialSourceChange,
	client Client,
	token credential.Secret,
) ([]credential.Change, error) {
	in.WriteConnections = func(ctx context.Context, tx *store.WriteTx, rows []globaldb.CredentialSource) error {
		if in.Source == nil || in.Reset {
			for _, r := range rows {
				if err := m.db.RemoveCredentialConnection(ctx, tx, r.ProfileID); err != nil {
					return err
				}
			}
		}
		if s := in.Source; s != nil {
			return m.db.SaveCredentialConnection(ctx, tx, globaldb.CredentialConnection{
				ProfileID:   s.ProfileID,
				SourceID:    s.SourceID,
				VaultsJSON:  s.VaultsJSON,
				ConnectedAt: s.ConnectedAt.Unix(),
			}, token.Reveal())
		}
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.clients == nil {
		return nil, credential.ErrSourceUnavailable
	}
	changes, err := m.db.ChangeCredentialSource(ctx, in)
	if err != nil {
		return nil, err
	}
	if in.Reset {
		for key := range m.clients {
			m.drop(key)
		}
	} else {
		m.drop(in.ProfileID)
	}
	if in.Source != nil {
		m.clients[in.ProfileID] = cachedClient{in.Source.SourceID, client}
	}
	return changes, nil
}
