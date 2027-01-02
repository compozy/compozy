// SPDX-License-Identifier: FSL-1.1-MIT

//go:build integration

package store_test

import (
	"context"
	"errors"
	"maps"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"github.com/compozy/compozy/internal/cloud/plan"
	"github.com/compozy/compozy/internal/cloud/store"
	"github.com/compozy/compozy/internal/testutil/remotetest"
)

func TestCloudStore(t *testing.T) {
	t.Parallel()

	t.Run("Should keep existing computers and protect allocated agent generations [IT-017]", func(t *testing.T) {
		t.Parallel()
		conn, migrations := openMigrations(t, remotetest.NewDatabase(t))
		if _, err := migrations.UpTo(t.Context(), 20); err != nil {
			t.Fatal(err)
		}
		execSQL(t, conn, releasedRowsSQL)
		before := releasedRows(t, conn)
		if _, err := migrations.UpTo(t.Context(), 21); err != nil {
			t.Fatal(err)
		}
		if !maps.Equal(before, releasedRows(t, conn)) {
			t.Fatal("owner migration changed existing rows")
		}
		execSQL(t, conn, `INSERT INTO agent_owner_generations
            (account_id,origin_id,generation,source_computer_id,target_computer_id,move_id,token_digest,state)
            VALUES ('acc_google','origin',2,'cmp_box','target','ab',sha256('token'),'released')`)
		if _, err := migrations.DownTo(t.Context(), 20); err == nil {
			t.Fatal("downgrade lost a generation")
		}
		var kept int
		err := conn.QueryRow(t.Context(), "SELECT count(*) FROM agent_owner_generations WHERE generation=2").Scan(&kept)
		if err != nil || kept != 1 {
			t.Fatalf("protected generations = %d, %v", kept, err)
		}
	})

	t.Run("Should keep active sessions and unapplied receipts while cleanup advances in batches", func(t *testing.T) {
		t.Parallel()
		conn, cloud := openCloudStore(t, remotetest.NewDatabase(t))
		ctx := t.Context()
		now := time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC)
		_, err := conn.Exec(ctx, `INSERT INTO accounts (id, email, name, first_sign_in_provider)
			VALUES ('acc_cleanup', 'owner@example.test', 'Owner', 'github');
			INSERT INTO cloud_web_sessions (id_sha256, account_id, expires_at)
			SELECT convert_to(i::text, 'UTF8'), 'acc_cleanup', '2026-01-01' FROM generate_series(1,501) i;
			INSERT INTO cloud_web_sessions (id_sha256, account_id, expires_at)
			VALUES ('live', 'acc_cleanup', '2026-12-01');
			INSERT INTO revenuecat_events (event_id, type, received_at, applied_at)
			VALUES ('pending', 'renewal', '2026-01-01', NULL), ('old', 'renewal', '2026-01-01', '2026-01-01');
			INSERT INTO stripe_events (event_id, type, received_at, processed_at)
			VALUES ('recent', 'paid', '2026-11-01', '2026-11-01'), ('old', 'paid', '2026-01-01', '2026-01-01')`)
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []int{2, 1} {
			if err := cloud.CompactExpiredRecords(ctx, now); err != nil {
				t.Fatal(err)
			}
			var sessions int
			var stripe, revenue string
			err := conn.QueryRow(ctx, `SELECT count(*), (SELECT event_id FROM stripe_events),
				(SELECT event_id FROM revenuecat_events) FROM cloud_web_sessions`).Scan(&sessions, &stripe, &revenue)
			if err != nil || sessions != want || stripe != "recent" || revenue != "pending" {
				t.Fatalf("sessions = %d, Stripe = %q, RevenueCat = %q: %v", sessions, stripe, revenue, err)
			}
		}
	})

	t.Run("Should retain the deletion recipient and job language after account removal", func(t *testing.T) {
		t.Parallel()
		conn, cloud := openCloudStore(t, remotetest.NewDatabase(t))
		ctx := t.Context()
		now := time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC)
		const id = "acc_locale"
		const address = "recipient@example.test"
		if _, err := conn.Exec(ctx, `INSERT INTO accounts (id, email, name, first_sign_in_provider)
			VALUES ($1, $2, 'Recipient', 'github')`, id, address); err != nil {
			t.Fatal(err)
		}
		legacy, err := cloud.LockAuthAccount(ctx, id)
		if err != nil || legacy.Locale != "" {
			t.Fatalf("account without a saved language = %q, %v", legacy.Locale, err)
		}
		_, err = conn.Exec(ctx, "UPDATE accounts SET locale = 'fr' WHERE id = $1", id)
		if pgErr, ok := errors.AsType[*pgconn.PgError](err); !ok || pgErr.Code != "23514" {
			t.Fatalf("unregistered account language = %v", err)
		}
		if _, err := conn.Exec(
			ctx,
			"UPDATE accounts SET locale = 'pt-BR', state = 'deleting' WHERE id = $1",
			id,
		); err != nil {
			t.Fatal(err)
		}
		if err := cloud.BeginAccountDeletion(ctx, id, now); err != nil {
			t.Fatal(err)
		}
		_, err = conn.Exec(ctx, "UPDATE account_deletion_jobs SET locale = 'fr' WHERE account_id = $1", id)
		if pgErr, ok := errors.AsType[*pgconn.PgError](err); !ok || pgErr.Code != "23514" {
			t.Fatalf("unregistered job language = %v", err)
		}
		if _, err := conn.Exec(ctx, "UPDATE accounts SET locale = 'en' WHERE id = $1", id); err != nil {
			t.Fatal(err)
		}
		claim, claimed, err := cloud.ClaimAccountDeletion(ctx, id, now, now.Add(time.Minute))
		if err != nil || !claimed {
			t.Fatalf("claimed = %v, %v", claimed, err)
		}
		if err := cloud.Transaction(ctx, func(q *store.Queries) error {
			return q.FinishAccountDeletion(ctx, id, now)
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := cloud.LockAuthAccount(ctx, id); !errors.Is(err, store.ErrAuthNotFound) {
			t.Fatalf("account after deletion = %v", err)
		}
		if claim.Email != address || claim.Locale != "pt-BR" {
			t.Fatalf("deletion claim lost the original recipient or locale: %+v", claim)
		}
	})

	t.Run("Should count only linked enabled computers and active reservations (UT-004)", func(t *testing.T) {
		t.Parallel()
		db := remotetest.NewDatabase(t)
		conn, cloud := openCloudStore(t, db)
		ctx := t.Context()
		now := time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC)
		seedPlanUsage(t, conn, now)
		if err := cloud.Transaction(ctx, func(q *store.Queries) error {
			if err := q.LockPlanAccount(ctx, "acc_a"); err != nil {
				return err
			}
			usage, err := q.PlanUsage(ctx, "acc_a", now)
			if err != nil {
				return err
			}
			if usage != (plan.Usage{}) {
				t.Errorf("inactive rows used slots: %+v", usage)
			}
			return plan.CanReserve(plan.Free, usage)
		}); err != nil {
			t.Fatalf("reserve with inactive usage: %v", err)
		}

		if _, err := conn.Exec(ctx, "UPDATE computers SET plan_limited = false WHERE id = 'cmp_limited'"); err != nil {
			t.Fatal(err)
		}
		if _, err := conn.Exec(
			ctx,
			"UPDATE slot_reservations SET released_at = NULL WHERE id = 'rsv_released'",
		); err != nil {
			t.Fatal(err)
		}
		usage, err := cloud.PlanUsage(ctx, "acc_a", now)
		if err != nil || usage.EnabledComputers != 1 || usage.ActiveReservations != 1 {
			t.Fatalf("counted usage = %+v, %v for schema %s", usage, err, db.Schema)
		}
		if err := plan.CanReserve(plan.Free, usage); !errors.Is(err, plan.ErrLimitReached) {
			t.Fatalf("Free plan accepted active usage: %v", err)
		}
	})

	t.Run("Should enforce append-only audit storage and compact expired rows (UT-139)", func(t *testing.T) {
		t.Parallel()
		db := remotetest.NewOwnedDatabase(t)
		conn, cloud := openCloudStore(t, db)
		ctx := t.Context()
		var nonSuperuserOwner bool
		if err := conn.QueryRow(ctx, `
			SELECT NOT r.rolsuper AND r.rolcanlogin AND r.rolname = session_user AND r.rolname = current_user
			FROM pg_database d JOIN pg_roles r ON r.oid = d.datdba WHERE d.datname = current_database()
		`).Scan(&nonSuperuserOwner); err != nil || !nonSuperuserOwner {
			t.Fatalf("expected to connect as a non-superuser database owner, got %t: %v", nonSuperuserOwner, err)
		}
		now := time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC)
		old := now.AddDate(-1, 0, -1)
		safe := map[string]any{"device_name": "laptop", "location": "Lisbon, PT"}
		for _, event := range []store.SecurityEvent{
			{Type: "device_enrolled", Actor: "account:dev_fixture", At: old, Details: safe},
			{Type: "device_enrolled", Actor: "account:dev_fixture", At: old, Details: safe},
			{Type: "device_revoked", Actor: "system", At: old},
			{Type: "gate_policy_changed", Actor: "admin:operator@example.test", At: now.AddDate(-1, 0, 0)},
		} {
			if err := cloud.AppendSecurityEvent(ctx, event); err != nil {
				t.Fatal(err)
			}
		}
		for _, key := range []string{"token", "secret", "refresh_token", "password", "ip"} {
			event := store.SecurityEvent{
				Type: "device_enrolled", Actor: "system", At: now,
				Details: map[string]any{"nested": []any{map[string]any{key: "unsafe"}}},
			}
			if err := cloud.AppendSecurityEvent(ctx, event); !errors.Is(err, store.ErrSecurityEventDetails) {
				t.Errorf("accepted %s details: %v", key, err)
			}
		}
		if _, err := conn.Exec(ctx, "SET compozy.security_event_retention = 'on'"); err != nil {
			t.Fatal(err)
		}
		for _, query := range []string{
			"UPDATE security_events SET type = 'changed'",
			"DELETE FROM security_events",
			"TRUNCATE security_events CASCADE",
		} {
			_, err := conn.Exec(ctx, query)
			if pgErr, ok := errors.AsType[*pgconn.PgError](err); !ok || pgErr.Code != "55000" {
				t.Errorf("%s: expected append-only rejection, got %v", query, err)
			}
		}
		for range 2 {
			if err := cloud.CompactSecurityEvents(ctx, now); err != nil {
				t.Fatalf("compact old audit records: %v", err)
			}
		}
		assertAuditRetention(t, conn)
		assertRetentionMarkerRestored(t, conn, now.AddDate(-1, 0, 0))
	})
}

const (
	releasedSchema = 15
	mobileSchema   = 16
)

func TestCloudMobileMigration(t *testing.T) {
	t.Parallel()

	t.Run("Should preserve registrations and queued reminders without notice consent [IT-025]", func(t *testing.T) {
		t.Parallel()
		conn, migrations := openMigrations(t, remotetest.NewDatabase(t))
		if _, err := migrations.UpTo(t.Context(), 19); err != nil {
			t.Fatal(err)
		}
		execSQL(t, conn, releasedRowsSQL)
		execSQL(t, conn, `INSERT INTO devices (id, account_id, name, kind)
            VALUES ('dev_phone', 'acc_google', 'Phone', 'mobile');
            INSERT INTO push_registrations (device_id, platform, token, environment, finished)
            VALUES ('dev_phone', 'apns', 'token', 'sandbox', true);
            INSERT INTO push_outbox (id, event_id, device_id, account_id, computer_id, session_id,
                group_key, seq, kind, state, payload)
            VALUES ('pob_1', 'evt_1', 'dev_phone', 'acc_google', 'cmp_box', 'ses_1',
                'group', 1, 'reminder', 'queued', '{"silent":true}')`)
		if _, err := migrations.UpTo(t.Context(), 20); err != nil {
			t.Fatal(err)
		}
		var kept int
		if err := conn.QueryRow(t.Context(), `SELECT count(*) FROM push_registrations JOIN push_outbox USING(device_id)
            WHERE NOT notices AND finished AND token = 'token' AND kind = 'reminder' AND state = 'queued'
                AND NOT dispatch_possible
                AND payload = '{"silent":true}'::jsonb`).Scan(&kept); err != nil || kept != 1 {
			t.Fatalf("preserved rows = %d, %v", kept, err)
		}
		execSQL(t, conn, "UPDATE push_registrations SET notices = true")
		if _, err := migrations.DownTo(t.Context(), 19); err == nil {
			t.Fatal("downgrade lost consent")
		}
	})

	t.Run(
		"Should keep released rows and refuse a downgrade while new values exist (IT-017, IT-024)",
		func(t *testing.T) {
			t.Parallel()
			conn, migrations := openMigrations(t, remotetest.NewDatabase(t))
			if _, err := migrations.UpTo(t.Context(), releasedSchema); err != nil {
				t.Fatal(err)
			}
			execSQL(t, conn, releasedRowsSQL)
			before := releasedRows(t, conn)
			if _, err := migrations.UpTo(t.Context(), mobileSchema); err != nil {
				t.Fatal(err)
			}
			if after := releasedRows(t, conn); !maps.Equal(after, before) {
				t.Fatalf("released rows changed in the upgrade:\nbefore %v\nafter  %v", before, after)
			}
			var changed int
			if err := conn.QueryRow(t.Context(), nonDefaultMobileColumnsSQL).
				Scan(&changed); err != nil ||
				changed != 0 {
				t.Fatalf("released rows with a non-default mobile column = %d, %v", changed, err)
			}
			assertGuardedDowngrade(t, conn, migrations)
			if after := releasedRows(t, conn); !maps.Equal(after, before) {
				t.Fatalf("released rows changed in the downgrade:\nbefore %v\nafter  %v", before, after)
			}
		},
	)

	t.Run("Should accept the new values on a fresh database and refuse its downgrade (IT-024)", func(t *testing.T) {
		t.Parallel()
		conn, migrations := openMigrations(t, remotetest.NewDatabase(t))
		if _, err := migrations.UpTo(t.Context(), mobileSchema); err != nil {
			t.Fatal(err)
		}
		assertGuardedDowngrade(t, conn, migrations)
	})

	t.Run("Should reject mixed sign-in shapes and keep store subscriptions as orphans", func(t *testing.T) {
		t.Parallel()
		conn, _ := openCloudStore(t, remotetest.NewDatabase(t))
		execSQL(t, conn, `INSERT INTO accounts (id, email, name, first_sign_in_provider)
			VALUES ('acc_owner', 'owner@example.test', 'Owner', 'apple')`)
		const attempt = `INSERT INTO cloud_oauth_attempts (state_sha256, provider, pkce_verifier_enc, nonce_sha256,
			max_age_zero, created_at, expires_at, cookie_sha256, browser_request, mobile_redirect_uri,
			mobile_code_challenge, mobile_purpose) VALUES ('\x01', 'google', '\x01', '\x01', false, now(), now(), `
		for name, statement := range map[string]string{
			"mobile attempt with a cookie":    attempt + `'\x01', NULL, 'https://app.test', 'challenge', 'enroll')`,
			"mobile attempt without a target": attempt + `NULL, NULL, NULL, 'challenge', 'enroll')`,
			"mobile browser attempt":          attempt + `'\x01', '{}', 'https://app.test', 'challenge', 'enroll')`,
			"browser attempt with no cookie":  attempt + `NULL, '{}', NULL, NULL, NULL)`,
			"unknown mobile purpose":          attempt + `NULL, NULL, 'https://app.test', 'challenge', 'admin')`,
			"unknown device kind": `INSERT INTO devices (id, account_id, name, kind)
				VALUES ('dev_tablet', 'acc_owner', 'Tablet', 'tablet')`,
			"Stripe subscription without an account": `INSERT INTO subscriptions (id, source, status)
				VALUES ('sub_stripe', 'stripe', 'active')`,
			"enroll code with a fresh login": `INSERT INTO mobile_auth_codes (code_sha256, account_id, provider, purpose,
				code_challenge, redirect_uri, fresh_auth, expires_at) VALUES (sha256('a'), 'acc_owner', 'google', 'enroll',
				'challenge', 'https://app.test', true, now())`,
			"enroll code without an account": `INSERT INTO mobile_auth_codes (code_sha256, provider, purpose,
				code_challenge, redirect_uri, expires_at) VALUES (sha256('b'), 'google', 'enroll',
				'challenge', 'https://app.test', now())`,
		} {
			_, err := conn.Exec(t.Context(), statement)
			if pgErr, ok := errors.AsType[*pgconn.PgError](err); !ok || pgErr.Code != "23514" {
				t.Errorf("%s: error = %v, want a check violation", name, err)
			}
		}

		execSQL(t, conn, `INSERT INTO subscriptions (id, source, account_id, status) VALUES
			('sub_apple', 'apple', 'acc_owner', 'active'), ('sub_play', 'google_play', 'acc_owner', 'active'),
			('sub_gift', 'complimentary', 'acc_owner', 'active')`)
		execSQL(t, conn, "DELETE FROM accounts WHERE id = 'acc_owner'")
		var orphans, rows int
		if err := conn.QueryRow(t.Context(), `SELECT count(*) FILTER (WHERE account_id IS NULL
			AND source IN ('apple', 'google_play')), count(*) FROM subscriptions`).Scan(&orphans, &rows); err != nil {
			t.Fatal(err)
		}
		if orphans != 2 || rows != 2 {
			t.Fatalf("subscriptions after account deletion = %d orphans of %d rows, want 2 of 2", orphans, rows)
		}
	})
}

// assertGuardedDowngrade inserts each value that only the mobile schema accepts. Each one must stop
// the downgrade. The database ends at the released schema with no row of this check.
func assertGuardedDowngrade(t *testing.T, conn *pgx.Conn, migrations *goose.Provider) {
	t.Helper()
	execSQL(t, conn, `INSERT INTO accounts (id, email, name, first_sign_in_provider)
			VALUES ('acc_base', 'base@example.test', 'Base', 'google');
		INSERT INTO devices (id, account_id, name, kind) VALUES ('dev_base', 'acc_base', 'Base', 'desktop');
		INSERT INTO device_keys (jkt, device_id, public_jwk, state) VALUES ('jkt_base', 'dev_base', '{}', 'active');
		INSERT INTO device_grants
			(device_code_sha256, user_code, client_name, client_platform, installation_id, expires_at)
			VALUES ('\xaa', 'BASE-CODE', 'CLI', 'linux', 'inst_base', now())`)
	const attempt = `INSERT INTO cloud_oauth_attempts (state_sha256, provider, pkce_verifier_enc, nonce_sha256,
		max_age_zero, created_at, expires_at, device_code_sha256, cookie_sha256, mobile_redirect_uri,
		mobile_code_challenge, mobile_purpose) VALUES ('\xbb', `
	for _, tt := range []struct{ name, insert, remove string }{
		{
			"Apple account", `INSERT INTO accounts (id, email, name, first_sign_in_provider)
				VALUES ('acc_apple', 'apple@example.test', 'Apple', 'apple')`,
			"DELETE FROM accounts WHERE id = 'acc_apple'",
		},
		{
			"Apple identity", `INSERT INTO identities (provider, subject, account_id, email)
				VALUES ('apple', 'A1', 'acc_base', 'apple@example.test')`,
			"DELETE FROM identities WHERE provider = 'apple'",
		},
		{
			"Apple device grant", `INSERT INTO device_grants (device_code_sha256, user_code, provider, client_name,
				client_platform, installation_id, expires_at)
				VALUES ('\xbb', 'APPLE-CODE', 'apple', 'CLI', 'linux', 'inst_base', now())`,
			"DELETE FROM device_grants WHERE provider = 'apple'",
		},
		{
			"Apple enrollment token", `INSERT INTO enrollment_tokens (token_sha256, account_id, device_code_sha256,
				provider, expires_at) VALUES ('\xbb', 'acc_base', '\xaa', 'apple', now())`,
			"DELETE FROM enrollment_tokens WHERE provider = 'apple'",
		},
		{
			"Apple device session", `INSERT INTO device_sessions (id, account_id, device_id, jkt,
				refresh_token_sha256, provider) VALUES ('ds_apple', 'acc_base', 'dev_base', 'jkt_base', '\xbb', 'apple')`,
			"DELETE FROM device_sessions WHERE provider = 'apple'",
		},
		{
			"Apple activation attempt",
			attempt + `'apple', '\x01', '\x01', false, now(), now(), '\xaa', '\x01', NULL, NULL, NULL)`,
			"DELETE FROM cloud_oauth_attempts WHERE provider = 'apple'",
		},
		{
			"mobile attempt",
			attempt + `'google', '\x01', '\x01', false, now(), now(), NULL, NULL, 'https://app.test', 'challenge', 'enroll')`,
			"DELETE FROM cloud_oauth_attempts WHERE mobile_purpose IS NOT NULL",
		},
		{
			"mobile device", `INSERT INTO devices (id, account_id, name, kind, platform)
				VALUES ('dev_phone', 'acc_base', 'Phone', 'mobile', 'ios')`,
			"DELETE FROM devices WHERE kind = 'mobile'",
		},
		{
			"App Store subscription", `INSERT INTO subscriptions (id, source, account_id, status)
				VALUES ('sub_apple', 'apple', 'acc_base', 'active')`,
			"DELETE FROM subscriptions WHERE source = 'apple'",
		},
		{
			"Google Play subscription", `INSERT INTO subscriptions (id, source, account_id, status)
				VALUES ('sub_play', 'google_play', 'acc_base', 'active')`,
			"DELETE FROM subscriptions WHERE source = 'google_play'",
		},
		{
			"orphan subscription", `INSERT INTO subscriptions (id, source, status)
				VALUES ('sub_orphan', 'apple', 'expired')`,
			"DELETE FROM subscriptions WHERE account_id IS NULL",
		},
	} {
		execSQL(t, conn, tt.insert)
		_, err := migrations.DownTo(t.Context(), releasedSchema)
		if pgErr, ok := errors.AsType[*pgconn.PgError](err); !ok || pgErr.Code != "55000" {
			t.Fatalf("downgrade with an %s = %v, want a refusal", tt.name, err)
		}
		execSQL(t, conn, tt.remove)
	}
	execSQL(t, conn, `DELETE FROM accounts WHERE id = 'acc_base';
		DELETE FROM device_grants WHERE user_code = 'BASE-CODE'`)
	if _, err := migrations.DownTo(t.Context(), releasedSchema); err != nil {
		t.Fatalf("downgrade without new values: %v", err)
	}
	if version, err := migrations.GetDBVersion(t.Context()); err != nil || version != releasedSchema {
		t.Fatalf("schema version after the downgrade = %d, %v", version, err)
	}
}

// openMigrations returns a provider of the migration files and a connection that keeps no
// prepared statement across schema changes.
func openMigrations(t *testing.T, db *remotetest.Database) (*pgx.Conn, *goose.Provider) {
	t.Helper()
	config, err := pgx.ParseConfig(db.Config(t, "goose").DirectDSN)
	if err != nil {
		t.Fatal(err)
	}
	migrations, err := goose.NewProvider(
		goose.DialectPostgres, stdlib.OpenDB(*config), os.DirFS("migrations"), goose.WithDisableGlobalRegistry(true),
	)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := migrations.Close(); err != nil {
			t.Errorf("close migration database: %v", err)
		}
	})
	config.DefaultQueryExecMode = pgx.QueryExecModeSimpleProtocol
	conn, err := pgx.ConnectConfig(t.Context(), config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := conn.Close(ctx); err != nil {
			t.Errorf("close Postgres connection: %v", err)
		}
	})
	return conn, migrations
}

func execSQL(t *testing.T, conn *pgx.Conn, statement string) {
	t.Helper()
	if _, err := conn.Exec(t.Context(), statement); err != nil {
		t.Fatalf("prepare rows: %v", err)
	}
}

// mobileColumns has each released table that the mobile migration changes, with its added columns.
var mobileColumns = map[string]string{
	"accounts": "", "identities": "", "device_keys": "", "device_grants": "", "enrollment_tokens": "",
	"device_sessions":       "",
	"devices":               "platform,model,last_fresh_auth_at",
	"computers":             "reported_version,capabilities",
	"account_deletion_jobs": "store_cleanup_done",
	"cloud_oauth_attempts":  "mobile_redirect_uri,mobile_code_challenge,mobile_purpose,mobile_client_state",
	"subscriptions": "store_product_id,store_original_transaction_id,store_environment,store_status," +
		"revenuecat_synced_at",
}

// releasedRows returns the released columns of every row, by table.
func releasedRows(t *testing.T, conn *pgx.Conn) map[string]string {
	t.Helper()
	result := make(map[string]string, len(mobileColumns))
	for table, added := range mobileColumns {
		var rows string
		if err := conn.QueryRow(t.Context(), "SELECT jsonb_agg(item ORDER BY item)::text FROM (SELECT to_jsonb(released_row) - '{"+
			added+"}'::text[] AS item FROM "+table+" AS released_row) AS items").
			Scan(&rows); err != nil {
			t.Fatalf("read released rows of %s: %v", table, err)
		}
		result[table] = rows
	}
	return result
}

const nonDefaultMobileColumnsSQL = `SELECT
	(SELECT count(*) FROM devices WHERE num_nonnulls(platform, model, last_fresh_auth_at) > 0)
	+ (SELECT count(*) FROM computers WHERE reported_version IS NOT NULL OR capabilities <> '{}')
	+ (SELECT count(*) FROM account_deletion_jobs WHERE store_cleanup_done)
	+ (SELECT count(*) FROM cloud_oauth_attempts WHERE num_nonnulls(
		mobile_redirect_uri, mobile_code_challenge, mobile_purpose, mobile_client_state) > 0)
	+ (SELECT count(*) FROM subscriptions WHERE num_nonnulls(store_product_id, store_original_transaction_id,
		store_environment, store_status, revenuecat_synced_at) > 0)`

const releasedRowsSQL = `
	INSERT INTO accounts (id, email, name, first_sign_in_provider, locale, security_epoch) VALUES
		('acc_google', 'google@example.test', 'Google', 'google', 'pt-BR', 7),
		('acc_github', 'github@example.test', 'GitHub', 'github', NULL, 1);
	INSERT INTO identities (provider, subject, account_id, email) VALUES
		('google', 'G1', 'acc_google', 'google@example.test'), ('github', '42', 'acc_github', 'github@example.test');
	INSERT INTO devices (id, account_id, name, kind, admin) VALUES
		('dev_desktop', 'acc_google', 'Desktop', 'desktop', true), ('dev_cli', 'acc_github', 'CLI', 'cli', true),
		('dev_browser', 'acc_google', 'Browser', 'browser', false);
	INSERT INTO device_keys (jkt, device_id, public_jwk, state) VALUES
		('jkt_desktop', 'dev_desktop', '{}', 'active'), ('jkt_cli', 'dev_cli', '{}', 'active');
	INSERT INTO device_sessions (id, account_id, device_id, jkt, refresh_token_sha256, provider) VALUES
		('ds_desktop', 'acc_google', 'dev_desktop', 'jkt_desktop', '\x01', 'google'),
		('ds_cli', 'acc_github', 'dev_cli', 'jkt_cli', '\x02', 'github');
	INSERT INTO device_grants (device_code_sha256, user_code, provider, client_name, client_platform,
		installation_id, state, account_id, expires_at) VALUES
		('\x01', 'AAAA-AAAA', 'github', 'CLI', 'linux', 'inst_1', 'authorized', 'acc_github', now()),
		('\x02', 'BBBB-BBBB', NULL, 'CLI', 'linux', 'inst_2', 'pending', NULL, now());
	INSERT INTO enrollment_tokens (token_sha256, account_id, device_code_sha256, provider, expires_at)
		VALUES ('\x01', 'acc_github', '\x01', 'github', now());
	INSERT INTO cloud_oauth_attempts (state_sha256, device_code_sha256, browser_request, provider, cookie_sha256,
		pkce_verifier_enc, nonce_sha256, max_age_zero, created_at, expires_at) VALUES
		('\x01', '\x02', NULL, 'google', '\x01', '\x01', '\x01', true, now(), now()),
		('\x02', NULL, '{"hostname": "box.compozy.run"}', 'github', '\x02', '\x02', '\x02', false, now(), now());
	INSERT INTO subscriptions (id, source, account_id, status, stripe_customer_id, price_id, interval) VALUES
		('sub_stripe', 'stripe', 'acc_google', 'active', 'cus_1', 'price_1', 'year'),
		('sub_gift', 'complimentary', 'acc_github', 'active', NULL, NULL, NULL);
	INSERT INTO computers (id, account_id, name, platform, version, computer_jwk, tls_root_sha256, remote_enabled)
		VALUES ('cmp_box', 'acc_google', 'Box', 'linux_x86_64', '0.7.0', '{}', 'root', true);
	INSERT INTO account_deletion_jobs (account_id, requested_at, step, retry_at, locale)
		VALUES ('acc_github', now(), 4, now(), 'en')`

func openCloudStore(t *testing.T, db *remotetest.Database) (*pgx.Conn, *store.Store) {
	t.Helper()
	db.Migrate(t)
	cfg := db.Config(t, "store")
	cloud, err := store.Open(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cloud.Close)
	conn, err := cloud.ConnectDirect(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := conn.Close(ctx); err != nil {
			t.Errorf("close Postgres connection: %v", err)
		}
	})
	return conn, cloud
}

func seedPlanUsage(t *testing.T, conn *pgx.Conn, now time.Time) {
	t.Helper()
	ctx := t.Context()
	queries := []string{
		`INSERT INTO accounts (id, email, name, first_sign_in_provider)
		  VALUES ('acc_a', 'a@example.test', 'A', 'github'), ('acc_b', 'b@example.test', 'B', 'google')`,
		`INSERT INTO devices (id, account_id, name, kind) VALUES ('dev_a', 'acc_a', 'A', 'cli')`,
		`INSERT INTO computers (id, account_id, name, platform, version, computer_jwk, tls_root_sha256,
		                        remote_enabled, plan_limited, unlinked_at)
		  VALUES ('cmp_limited', 'acc_a', 'Limited', 'linux_x86_64', '0.8.0', '{}', 'root', true, true, NULL),
		         ('cmp_disabled', 'acc_a', 'Disabled', 'linux_x86_64', '0.8.0', '{}', 'root', false, false, NULL),
		         ('cmp_unlinked', 'acc_a', 'Unlinked', 'linux_x86_64', '0.8.0', '{}', 'root', true, false, now()),
		         ('cmp_other', 'acc_b', 'Other', 'linux_x86_64', '0.8.0', '{}', 'root', true, false, NULL)`,
	}
	for _, query := range queries {
		if _, err := conn.Exec(ctx, query); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := conn.Exec(ctx, `INSERT INTO slot_reservations
	    (id, account_id, device_id, expires_at, consumed_at, released_at)
	    VALUES ('rsv_released', 'acc_a', 'dev_a', $2, NULL, $1),
	           ('rsv_consumed', 'acc_a', 'dev_a', $2, $1, NULL),
	           ('rsv_expired', 'acc_a', 'dev_a', $1, NULL, NULL)`, now, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
}

func assertAuditRetention(t *testing.T, conn *pgx.Conn) {
	t.Helper()
	var types []string
	if err := conn.QueryRow(t.Context(), "SELECT array_agg(type) FROM security_events").Scan(&types); err != nil {
		t.Fatal(err)
	}
	if len(types) != 1 || types[0] != "gate_policy_changed" {
		t.Fatalf("remaining audit rows = %v", types)
	}
	rows, err := conn.Query(t.Context(), "SELECT type, count FROM security_event_counts")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	counts := map[string]int64{}
	for rows.Next() {
		var typ string
		var count int64
		if err := rows.Scan(&typ, &count); err != nil {
			t.Fatal(err)
		}
		counts[typ] = count
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if !maps.Equal(counts, map[string]int64{"device_enrolled": 2, "device_revoked": 1}) {
		t.Fatalf("compacted counts = %v", counts)
	}
}

func assertRetentionMarkerRestored(t *testing.T, conn *pgx.Conn, cutoff time.Time) {
	t.Helper()
	ctx := t.Context()
	err := pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SET LOCAL compozy.security_event_retention = 'off'"); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "INSERT INTO security_event_retention (cutoff) VALUES ($1)", cutoff); err != nil {
			return err
		}
		var marker string
		if err := tx.QueryRow(ctx, "SELECT current_setting('compozy.security_event_retention')").
			Scan(&marker); err != nil {
			return err
		}
		if marker != "off" {
			t.Errorf("retention marker after compaction = %q, want previous value %q", marker, "off")
		}
		return nil
	})
	if err != nil {
		t.Fatalf("check retention marker in an open transaction: %v", err)
	}
}
