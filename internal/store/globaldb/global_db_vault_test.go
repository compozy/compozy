package globaldb

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/vault"
)

func TestGlobalDBVaultSecretsCRUD(t *testing.T) {
	t.Parallel()

	t.Run(
		"Should commit and remove a credential token with its source and roll back a failed rotation",
		func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			db := openTestGlobalDB(t)
			service, err := db.vaultService()
			if err != nil {
				t.Fatal(err)
			}
			source := CredentialConnection{
				ProfileID:   store.DefaultProfileID,
				SourceID:    "csr_first",
				VaultsJSON:  "[]",
				ConnectedAt: 1,
			}
			save := func(token string) error {
				return store.ExecuteWrite(ctx, db.DB(), func(ctx context.Context, tx *store.WriteTx) error {
					return db.SaveCredentialConnection(ctx, tx, source, token)
				})
			}
			if err := save("synthetic-first"); err != nil {
				t.Fatal(err)
			}
			source.SourceID = "csr_second"
			source.VaultsJSON = "invalid"
			if err := save("synthetic-second"); err == nil {
				t.Fatal("invalid source committed")
			}
			row, err := sqlcgen.New(db.DB()).CredentialSourceByProfile(ctx, source.ProfileID)
			if err != nil || row.SourceID != "csr_first" ||
				row.TokenRef != "vault:credentials/"+source.ProfileID+"/onepassword" {
				t.Fatal("failed rotation changed the source")
			}
			if token, err := service.ResolveCredentialToken(
				ctx,
				source.ProfileID,
			); err != nil ||
				token != "synthetic-first" {
				t.Fatal("failed rotation changed the token")
			}
			if err := store.ExecuteWrite(ctx, db.DB(), func(ctx context.Context, tx *store.WriteTx) error {
				return db.RemoveCredentialConnection(ctx, tx, source.ProfileID)
			}); err != nil {
				t.Fatal(err)
			}
			if _, err := service.ResolveCredentialToken(
				ctx,
				source.ProfileID,
			); !errors.Is(
				err,
				vault.ErrSecretNotFound,
			) {
				t.Fatal("disconnect retained the token")
			}
			if sources, err := sqlcgen.New(db.DB()).CredentialSources(ctx); err != nil || len(sources) != 0 {
				t.Fatal("disconnect retained the connection")
			}
		},
	)

	// Invariant: CLI vault observations neither acquire a writer nor upgrade its
	// database. Owner: global vault persistence; canonical suite: vault CRUD.
	t.Run("Should read a previous schema while another writer holds the database", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		old, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixThrough(t, "00001_baseline.sql"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := old.Close(); err != nil {
				t.Error(err)
			}
		})
		ref := "vault:providers/openai/api_key"
		if _, err := old.ExecContext(ctx, `INSERT INTO vault_secrets(ref,kind,encrypted_value,created_at,updated_at)
			VALUES (?,'api_key','fixture-ciphertext','2026-01-01T00:00:00Z','2026-01-01T00:00:00Z')`, ref); err != nil {
			t.Fatal(err)
		}
		before, err := store.Status(ctx, old, MigrationStream())
		if err != nil {
			t.Fatal(err)
		}
		err = store.ExecuteWrite(ctx, old, func(ctx context.Context, _ *store.WriteTx) error {
			readCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
			defer cancel()
			reader, err := OpenVaultReader(readCtx, path)
			if err != nil {
				return err
			}
			defer func() {
				if err := reader.Close(); err != nil {
					t.Error(err)
				}
			}()
			metadata, err := vault.ReadMetadata(readCtx, reader, ref)
			if err != nil {
				return err
			}
			if metadata.Ref != ref || metadata.Kind != "api_key" {
				t.Fatalf("metadata = %#v", metadata)
			}
			records, err := reader.ListVaultSecrets(readCtx, "")
			if err != nil {
				return err
			}
			if len(records) != 1 || records[0].EncryptedValue != "fixture-ciphertext" {
				t.Fatal("vault records changed")
			}
			if _, err := reader.db.ExecContext(readCtx, "DELETE FROM vault_secrets"); err == nil {
				t.Fatal("read-only connection accepted a mutation")
			}
			after, err := store.Status(readCtx, reader.db, MigrationStream())
			if err != nil {
				return err
			}
			if after != before {
				t.Fatalf("schema changed: before=%+v after=%+v", before, after)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	})

	t.Run("Should observe an absent vault without creating a database", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		reader, err := OpenVaultReader(t.Context(), path)
		if err != nil {
			t.Fatal(err)
		}
		defer func() {
			if err := reader.Close(); err != nil {
				t.Error(err)
			}
		}()
		if _, err := reader.GetVaultSecret(
			t.Context(),
			"vault:providers/openai/api_key",
		); !errors.Is(
			err,
			vault.ErrSecretNotFound,
		) {
			t.Fatalf("lookup = %v", err)
		}
		records, err := reader.ListVaultSecrets(t.Context(), "")
		if err != nil || len(records) != 0 {
			t.Fatalf("absent vault records = %d, error = %v", len(records), err)
		}
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("read-only observation created a database: %v", err)
		}
	})

	t.Run("Should atomically clear only the matching profile credential requirement", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		globalDB := openTestGlobalDB(t)
		now := time.Date(2026, 8, 22, 12, 0, 0, 0, time.UTC)
		if _, err := globalDB.DB().ExecContext(ctx, `
			INSERT INTO profiles (id, name, color, icon, emoji, state, created_at)
			VALUES
				('00000000000000000000000001', 'marketing', '#5fbf85', 'chart-line', NULL, 'active', ?),
				('00000000000000000000000002', 'engineering', '#8e8eb5', 'code', NULL, 'active', ?)`,
			formatTimestamp(now),
			formatTimestamp(now),
		); err != nil {
			t.Fatalf("insert profiles error = %v", err)
		}
		if _, err := globalDB.DB().ExecContext(ctx, `
			INSERT INTO profile_credential_requirements
				(profile_id, provider, slot, source_extension, declaration_digest, created_at)
			VALUES ('00000000000000000000000002', 'openai', 'api_key', 'engineering-kit', 'digest', ?)`,
			formatTimestamp(now),
		); err != nil {
			t.Fatalf("insert foreign profile credential requirement error = %v", err)
		}
		for _, slot := range []string{"api_key", "organization"} {
			if _, err := globalDB.DB().ExecContext(ctx, `
				INSERT INTO profile_credential_requirements
				(profile_id, provider, slot, source_extension, declaration_digest, created_at)
				VALUES ('00000000000000000000000001', 'openai', ?, 'growth-kit', 'digest', ?)`,
				slot,
				formatTimestamp(now),
			); err != nil {
				t.Fatalf("insert credential requirement %q error = %v", slot, err)
			}
		}
		if err := globalDB.PutVaultSecret(ctx, vault.Record{
			Ref:            "vault:profiles/marketing/providers/openai/api_key",
			Kind:           "api_key",
			EncryptedValue: "aes-gcm-v1:profile-ciphertext",
			CreatedAt:      now,
			UpdatedAt:      now,
		}); err != nil {
			t.Fatalf("PutVaultSecret(profile credential) error = %v", err)
		}
		var remaining int
		if err := globalDB.DB().QueryRowContext(
			ctx,
			`SELECT COUNT(*) FROM profile_credential_requirements WHERE profile_id = '00000000000000000000000001'`,
		).Scan(&remaining); err != nil {
			t.Fatalf("count requirements error = %v", err)
		}
		if remaining != 1 {
			t.Fatalf("remaining requirements = %d, want only the unrelated slot", remaining)
		}
		if err := globalDB.DB().QueryRowContext(
			ctx,
			`SELECT COUNT(*) FROM profile_credential_requirements
			 WHERE profile_id = '00000000000000000000000002'
			 AND provider = 'openai' AND slot = 'api_key'`,
		).Scan(&remaining); err != nil {
			t.Fatalf("count foreign profile requirement error = %v", err)
		}
		if remaining != 1 {
			t.Fatalf("foreign profile requirements = %d, want matching slot preserved", remaining)
		}
	})

	t.Run("Should persist list and delete encrypted vault secret records", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		globalDB := openTestGlobalDB(t)
		now := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)
		records := []vault.Record{
			{
				Ref:            "vault:providers/openrouter/api-key",
				Kind:           "api_key",
				EncryptedValue: "aes-gcm-v1:openrouter-ciphertext",
				CreatedAt:      now,
				UpdatedAt:      now,
			},
			{
				Ref:            "vault:providers/zai/api-key",
				Kind:           "api_key",
				EncryptedValue: "aes-gcm-v1:zai-ciphertext",
				CreatedAt:      now.Add(time.Minute),
				UpdatedAt:      now.Add(time.Minute),
			},
		}

		for _, record := range records {
			if err := globalDB.PutVaultSecret(ctx, record); err != nil {
				t.Fatalf("PutVaultSecret(%q) error = %v", record.Ref, err)
			}
		}

		got, err := globalDB.GetVaultSecret(ctx, "vault:providers/openrouter/api-key")
		if err != nil {
			t.Fatalf("GetVaultSecret(openrouter) error = %v", err)
		}
		if got.EncryptedValue != "aes-gcm-v1:openrouter-ciphertext" || got.Kind != "api_key" {
			t.Fatalf("GetVaultSecret(openrouter) = %#v, want encrypted record", got)
		}

		listed, err := globalDB.ListVaultSecrets(ctx, "vault:providers/")
		if err != nil {
			t.Fatalf("ListVaultSecrets() error = %v", err)
		}
		if len(listed) != 2 || listed[0].Ref != records[0].Ref || listed[1].Ref != records[1].Ref {
			t.Fatalf("ListVaultSecrets() = %#v, want both refs sorted by ref", listed)
		}

		if err := globalDB.DeleteVaultSecret(ctx, records[0].Ref); err != nil {
			t.Fatalf("DeleteVaultSecret(openrouter) error = %v", err)
		}
		if _, err := globalDB.GetVaultSecret(ctx, records[0].Ref); !errors.Is(err, vault.ErrSecretNotFound) {
			t.Fatalf("GetVaultSecret(deleted) error = %v, want ErrSecretNotFound", err)
		}
	})
}

func TestGlobalDBVaultCiphertextIdentityEnforcement(t *testing.T) {
	t.Parallel()

	const plaintext = "identity-bound-secret-value"
	tests := []struct {
		name       string
		resolveRef string
		tamper     func(vault.Record) vault.Record
	}{
		{
			name:       "Should reject ciphertext copied to another ref",
			resolveRef: "vault:providers/copied/api-key",
			tamper: func(record vault.Record) vault.Record {
				record.Ref = "vault:providers/copied/api-key"
				return record
			},
		},
		{
			name:       "Should reject ciphertext associated with another kind",
			resolveRef: "vault:providers/source/api-key",
			tamper: func(record vault.Record) vault.Record {
				record.Kind = "refresh_token"
				return record
			},
		},
		{
			name:       "Should reject obsolete ciphertext",
			resolveRef: "vault:providers/source/api-key",
			tamper: func(record vault.Record) vault.Record {
				record.EncryptedValue = "aes-gcm:obsolete"
				return record
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			ctx := testutil.Context(t)
			globalDB := openTestGlobalDB(t)
			service, err := globalDB.vaultService()
			if err != nil {
				t.Fatalf("vaultService() error = %v", err)
			}
			sourceRef := "vault:providers/source/api-key"
			if _, err := service.PutSecret(ctx, sourceRef, "api_key", plaintext); err != nil {
				t.Fatalf("PutSecret() error = %v", err)
			}
			resolved, err := service.ResolveRef(ctx, sourceRef)
			if err != nil {
				t.Fatalf("ResolveRef(source) error = %v", err)
			}
			if resolved != plaintext {
				t.Fatalf("ResolveRef(source) = %q, want original plaintext", resolved)
			}

			record, err := globalDB.GetVaultSecret(ctx, sourceRef)
			if err != nil {
				t.Fatalf("GetVaultSecret(source) error = %v", err)
			}
			if err := globalDB.PutVaultSecret(ctx, tc.tamper(record)); err != nil {
				t.Fatalf("PutVaultSecret(tampered) error = %v", err)
			}

			value, err := service.ResolveRef(ctx, tc.resolveRef)
			if err == nil {
				t.Fatalf("ResolveRef(tampered) = %q, want authentication failure", value)
			}
			if strings.Contains(err.Error(), plaintext) {
				t.Fatalf("ResolveRef(tampered) error leaked plaintext: %v", err)
			}
		})
	}
}

func TestGlobalDBVaultSecretValidation(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		record vault.Record
	}{
		{name: "Should reject empty secret ref", record: vault.Record{EncryptedValue: "aes-gcm-v1:ciphertext"}},
		{
			name:   "Should reject non secret ref",
			record: vault.Record{Ref: "env:OPENROUTER_API_KEY", EncryptedValue: "aes-gcm-v1:ciphertext"},
		},
		{name: "Should reject empty encrypted value", record: vault.Record{Ref: "vault:providers/openrouter/api-key"}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			globalDB := openTestGlobalDB(t)
			if err := globalDB.PutVaultSecret(testutil.Context(t), tc.record); err == nil {
				t.Fatalf("PutVaultSecret(%#v) error = nil, want validation failure", tc.record)
			}
		})
	}
}

func TestGlobalDBVaultSecretUpsert(t *testing.T) {
	t.Parallel()

	t.Run("Should update encrypted value and timestamp on upsert", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		globalDB := openTestGlobalDB(t)
		ref := "vault:providers/openrouter/api-key"
		createdAt := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)
		first := vault.Record{
			Ref:            ref,
			Kind:           "api_key",
			EncryptedValue: "aes-gcm-v1:first-ciphertext",
			CreatedAt:      createdAt,
			UpdatedAt:      createdAt,
		}
		if err := globalDB.PutVaultSecret(ctx, first); err != nil {
			t.Fatalf("PutVaultSecret(first) error = %v", err)
		}
		updatedAt := createdAt.Add(time.Hour)
		second := vault.Record{
			Ref:            ref,
			Kind:           "api_key",
			EncryptedValue: "aes-gcm-v1:second-ciphertext",
			CreatedAt:      createdAt.Add(-time.Hour),
			UpdatedAt:      updatedAt,
		}
		if err := globalDB.PutVaultSecret(ctx, second); err != nil {
			t.Fatalf("PutVaultSecret(second) error = %v", err)
		}

		got, err := globalDB.GetVaultSecret(ctx, ref)
		if err != nil {
			t.Fatalf("GetVaultSecret(%q) error = %v", ref, err)
		}
		if got.EncryptedValue != second.EncryptedValue || !got.UpdatedAt.Equal(updatedAt) {
			t.Fatalf("GetVaultSecret(%q) = %#v, want latest encrypted value and updated timestamp", ref, got)
		}
	})
}

func TestGlobalDBVaultSecretPrefixFiltering(t *testing.T) {
	t.Parallel()

	t.Run("Should match exact refs and children without matching sibling prefixes", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		globalDB := openTestGlobalDB(t)
		now := time.Date(2026, 5, 2, 12, 0, 0, 0, time.UTC)
		records := []vault.Record{
			{
				Ref:            "vault:sessions/sess-1/github-token",
				Kind:           "token",
				EncryptedValue: "aes-gcm-v1:sess-1",
				CreatedAt:      now,
				UpdatedAt:      now,
			},
			{
				Ref:            "vault:sessions/sess-10/github-token",
				Kind:           "token",
				EncryptedValue: "aes-gcm-v1:sess-10",
				CreatedAt:      now,
				UpdatedAt:      now,
			},
		}
		for _, record := range records {
			if err := globalDB.PutVaultSecret(ctx, record); err != nil {
				t.Fatalf("PutVaultSecret(%q) error = %v", record.Ref, err)
			}
		}

		listed, err := globalDB.ListVaultSecrets(ctx, "vault:sessions/sess-1")
		if err != nil {
			t.Fatalf("ListVaultSecrets() error = %v", err)
		}
		if len(listed) != 1 || listed[0].Ref != "vault:sessions/sess-1/github-token" {
			t.Fatalf("ListVaultSecrets() = %#v, want only sess-1 child", listed)
		}
	})
	// Invariant: orphan metadata lookup returns every instance of one exact encoded owner and no neighbors.
	// Owner: global Vault repository filtering; canonical suite: TestGlobalDBVaultSecretPrefixFiltering.
	t.Run("Should filter extension ownership before returning metadata", func(t *testing.T) {
		t.Parallel()
		db := openTestGlobalDB(t)
		const name = "encoded-owner"
		now := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
		owned := []string{
			vault.ExtensionSecretRef(name, "", "TOKEN"),
			vault.ExtensionProfileSecretRef(name, "profile", "ws-a", "TOKEN"),
			vault.ExtensionSecretRef(name, "Workspace B", "TOKEN"),
		}
		refs := append([]string{}, owned...)
		refs = append(refs, vault.ExtensionSecretRef(name+"-neighbor", "", "TOKEN"),
			vault.ExtensionSecretRef("other", name, "TOKEN"))
		for _, ref := range refs {
			if err := db.PutVaultSecret(
				t.Context(),
				vault.Record{Ref: ref, Kind: "token", EncryptedValue: "aes-gcm-v1:fixture",
					CreatedAt: now, UpdatedAt: now},
			); err != nil {
				t.Fatal(err)
			}
		}
		rows, err := db.ListExtensionVaultMetadata(t.Context(), name)
		if err != nil {
			t.Fatal(err)
		}
		got := make([]string, 0, len(rows))
		for _, row := range rows {
			got = append(got, row.Ref)
			if !row.Present || !row.CreatedAt.Equal(now) || !row.UpdatedAt.Equal(now) {
				t.Fatal("metadata projection changed")
			}
		}
		slices.Sort(owned)
		if !slices.Equal(got, owned) {
			t.Fatalf("owned metadata refs = %v, want %v", got, owned)
		}
	})
}

func TestGlobalDBVaultRefVersionAfterCommit(t *testing.T) {
	t.Parallel()

	t.Run(
		"Should keep rollback token valid when vault mutations are fenced or rolled back before commit",
		func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			db := openTestGlobalDB(t)
			svc, err := vault.NewService(db, vault.NewFileKeyProvider(t.TempDir(), nil))
			if err != nil {
				t.Fatalf("vault.NewService() error = %v", err)
			}
			const ref = "vault:providers/proxy/client_key"
			if _, err := svc.PutSecret(ctx, ref, "token", "initial"); err != nil {
				t.Fatalf("PutSecret(initial) error = %v", err)
			}
			rb, changed, err := svc.SwapSecret(ctx, ref, "token", "candidate")
			if err != nil || !changed {
				t.Fatalf("SwapSecret(candidate) changed=%v err=%v", changed, err)
			}
			versionBefore := db.refVersion(ref)
			currentRec, err := db.GetVaultSecret(ctx, ref)
			if err != nil {
				t.Fatalf("GetVaultSecret() error = %v", err)
			}

			fenceErr := errors.New("mutation commit fence denied")
			fencedCtx := store.ContextWithMutationCommitFence(ctx, func(context.Context) error {
				return fenceErr
			})
			now := time.Now().UTC()
			replacement := vault.Record{
				Ref:            ref,
				Kind:           "token",
				EncryptedValue: "aes-gcm-v1:fenced-replacement",
				CreatedAt:      now,
				UpdatedAt:      now,
			}

			if err := db.PutVaultSecret(fencedCtx, replacement); !errors.Is(err, fenceErr) {
				t.Fatalf("PutVaultSecret(fenced) error = %v, want %v", err, fenceErr)
			}
			if got := db.refVersion(ref); got != versionBefore {
				t.Fatalf("refVersion after fenced PutVaultSecret = %d, want %d", got, versionBefore)
			}

			if err := db.DeleteVaultSecret(fencedCtx, ref); !errors.Is(err, fenceErr) {
				t.Fatalf("DeleteVaultSecret(fenced) error = %v, want %v", err, fenceErr)
			}
			if got := db.refVersion(ref); got != versionBefore {
				t.Fatalf("refVersion after fenced DeleteVaultSecret = %d, want %d", got, versionBefore)
			}

			if ver, swapped, err := db.CompareAndSwapVaultSecret(
				fencedCtx,
				ref,
				&currentRec,
				versionBefore,
				&replacement,
			); !errors.Is(err, fenceErr) || swapped || ver != 0 {
				t.Fatalf(
					"CompareAndSwapVaultSecret(fenced) = (%d, %v, %v), want (0, false, %v)",
					ver,
					swapped,
					err,
					fenceErr,
				)
			}
			if got := db.refVersion(ref); got != versionBefore {
				t.Fatalf("refVersion after fenced CAS = %d, want %d", got, versionBefore)
			}

			rollbackErr := errors.New("forced transaction rollback")
			err = store.ExecuteWrite(ctx, db.DB(), func(txCtx context.Context, tx *store.WriteTx) error {
				txStore := transactionVaultStore{owner: db.VaultRepo, exec: tx}
				if putErr := txStore.PutVaultSecret(txCtx, replacement); putErr != nil {
					return putErr
				}
				return rollbackErr
			})
			if !errors.Is(err, rollbackErr) {
				t.Fatalf("ExecuteWrite(rollback) error = %v, want %v", err, rollbackErr)
			}
			if got := db.refVersion(ref); got != versionBefore {
				t.Fatalf("refVersion after rolled-back transactionVaultStore = %d, want %d", got, versionBefore)
			}

			reverted, err := svc.RevertSecret(ctx, rb)
			if err != nil || !reverted {
				t.Fatalf("RevertSecret() after uncommitted writes = (%v, %v), want (true, nil)", reverted, err)
			}
			gotValue, err := svc.ResolveRef(ctx, ref)
			if err != nil || gotValue != "initial" {
				t.Fatalf("ResolveRef() = %q (err=%v), want initial", gotValue, err)
			}
		},
	)

	t.Run("Should reject rollback token once an intervening write commits", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db := openTestGlobalDB(t)
		svc, err := vault.NewService(db, vault.NewFileKeyProvider(t.TempDir(), nil))
		if err != nil {
			t.Fatalf("vault.NewService() error = %v", err)
		}
		const ref = "vault:providers/proxy/management_key"
		if _, err := svc.PutSecret(ctx, ref, "token", "initial"); err != nil {
			t.Fatalf("PutSecret(initial) error = %v", err)
		}
		rb, changed, err := svc.SwapSecret(ctx, ref, "token", "candidate")
		if err != nil || !changed {
			t.Fatalf("SwapSecret(candidate) changed=%v err=%v", changed, err)
		}
		if _, err := svc.PutSecret(ctx, ref, "token", "rotated"); err != nil {
			t.Fatalf("PutSecret(rotated) error = %v", err)
		}
		reverted, err := svc.RevertSecret(ctx, rb)
		if err != nil || reverted {
			t.Fatalf("RevertSecret() after committed write = (%v, %v), want (false, nil)", reverted, err)
		}
		gotValue, err := svc.ResolveRef(ctx, ref)
		if err != nil || gotValue != "rotated" {
			t.Fatalf("ResolveRef() = %q (err=%v), want rotated", gotValue, err)
		}
	})
}
