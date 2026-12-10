package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	"strings"

	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/api/contract"
	diagnosticcontract "github.com/compozy/compozy/internal/diagnosticcontract"
	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
)

var localDatabaseMigrationLogger = slog.New(slog.NewTextHandler(io.Discard, nil))

type localDatabaseOpenError struct {
	Surface string
	Path    string
	Err     error
}

func (e *localDatabaseOpenError) Error() string {
	if e == nil {
		return "cli: local database open failed"
	}
	return fmt.Sprintf("cli: open %s database %q: %v", e.Surface, e.Path, e.Err)
}

func (e *localDatabaseOpenError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

func (e *localDatabaseOpenError) cliExitCode() int {
	return agentidentity.ExitConfigInvalid
}

func (e *localDatabaseOpenError) errorPayload() contract.ErrorPayload {
	if e == nil {
		return contract.ErrorPayload{}
	}
	code, title := localDatabaseMigrationDiagnostic(e.Err)
	category, ok := diagnosticcontract.DiagnosticCodeCategory(code)
	if !ok {
		category = diagnosticcontract.CategoryDaemon
	}
	message := "The local database could not be opened."
	if e.Err != nil {
		message = e.Err.Error()
	}
	item := diagnostics.NewItem(diagnostics.ItemSpec{
		ID:            "migrations." + code,
		Code:          code,
		Category:      category,
		Title:         title,
		Message:       message,
		Severity:      diagnosticcontract.SeverityError,
		DataFreshness: diagnosticcontract.FreshnessLive,
	},
		diagnostics.WithEvidence(map[string]any{
			"surface":        e.Surface,
			"offending_path": e.Path,
			"recovery_scope": "complete COMPOZY_HOME or workspace .compozy directory",
		}),
	)
	return contract.ErrorPayload{Error: diagnostics.Redact(e.Error()), Diagnostic: &item}
}

func localDatabaseMigrationDiagnostic(err error) (code string, title string) {
	if upgradeErr, ok := errors.AsType[*store.SQLiteUpgradeError](err); ok {
		switch upgradeErr.Code {
		case store.SQLiteUpgradeInProgress:
			return store.SQLiteUpgradeInProgress, "Database upgrade in progress"
		case store.SQLiteUpgradePending:
			return store.SQLiteUpgradePending, "Database upgrade pending"
		}
	}
	switch {
	case errors.Is(err, store.ErrLegacyDatabase):
		return diagnosticcontract.CodeLegacyDatabase, "Legacy database refused"
	case errors.Is(err, store.ErrSchemaAhead):
		return diagnosticcontract.CodeSchemaAhead, "Database schema is ahead"
	default:
		return diagnosticcontract.CodeDaemonUnavailable, "Local database unavailable"
	}
}

func openLocalGlobalDatabase(
	ctx context.Context,
	path string,
	surface string,
) (*globaldb.GlobalDB, error) {
	db, err := globaldb.OpenGlobalDB(store.WithMigrationLogger(ctx, localDatabaseMigrationLogger), path)
	if err != nil {
		reportedPath := strings.TrimSpace(path)
		if canonicalPath, pathErr := filepath.EvalSymlinks(reportedPath); pathErr == nil {
			reportedPath = canonicalPath
		}
		return nil, &localDatabaseOpenError{
			Surface: strings.TrimSpace(surface),
			Path:    reportedPath,
			Err:     err,
		}
	}
	return db, nil
}

// openLocalVaultReader never runs migrations or background recovery alongside a daemon.
func openLocalVaultReader(ctx context.Context, path, surface string) (*globaldb.VaultReader, error) {
	reader, err := globaldb.OpenVaultReader(store.WithMigrationLogger(ctx, localDatabaseMigrationLogger), path)
	if err != nil {
		return nil, &localDatabaseOpenError{
			Surface: strings.TrimSpace(surface),
			Path:    strings.TrimSpace(path),
			Err:     err,
		}
	}
	return reader, nil
}
