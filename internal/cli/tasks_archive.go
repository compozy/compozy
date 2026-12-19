package cli

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/spf13/cobra"
)

const (
	tasksArchiveCommandKey  = "tasks-archive"
	tasksArchiveExportKey   = "export"
	tasksArchiveOutFlag     = "out"
	tasksArchiveForceFlag   = "force"
	tasksArchiveStdoutPath  = "-"
	tasksArchiveSurfaceName = "tasks archive"
)

type tasksArchiveExportOptions struct {
	outPath      string
	workspaceRef string
	allProfiles  bool
	force        bool
}

type tasksArchiveExportReceipt struct {
	Path         string                                   `json:"path"`
	TotalRecords int64                                    `json:"total_records"`
	ByRecord     map[globaldb.TaskArchiveRecordKind]int64 `json:"by_record"`
}

func newTasksArchiveCommand(deps commandDeps) *cobra.Command {
	cmd := &cobra.Command{
		Use:   tasksArchiveCommandKey,
		Short: "Export archived Task records retained during upgrade",
	}
	cmd.AddCommand(newTasksArchiveExportCommand(deps))
	return cmd
}

func newTasksArchiveExportCommand(deps commandDeps) *cobra.Command {
	opts := tasksArchiveExportOptions{}
	cmd := &cobra.Command{
		Use:   tasksArchiveExportKey,
		Short: "Export archived Task records as redacted JSONL",
		Args:  cobra.NoArgs,
		Example: `  # Export archived Task records for the active profile
  compozy tasks-archive export --out tasks.jsonl

  # Stream archived Task records across all profiles to stdout
  compozy tasks-archive export --all-profiles --out -`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runTasksArchiveExportCommand(cmd, deps, opts)
		},
	}
	cmd.Flags().StringVar(&opts.outPath, tasksArchiveOutFlag, "", "Destination JSONL file path or - for stdout")
	cmd.Flags().StringVar(
		&opts.workspaceRef,
		workspaceFlagName,
		"",
		"Filter by workspace (ID, name, path, or @user)",
	)
	cmd.Flags().BoolVar(
		&opts.allProfiles,
		allProfilesFlagName,
		false,
		"Export archived records across every profile",
	)
	cmd.Flags().BoolVar(&opts.force, tasksArchiveForceFlag, false, "Overwrite an existing destination file")
	mustMarkFlagRequired(cmd, tasksArchiveOutFlag)
	return cmd
}

func runTasksArchiveExportCommand(
	cmd *cobra.Command,
	deps commandDeps,
	opts tasksArchiveExportOptions,
) (runErr error) {
	outPath := strings.TrimSpace(opts.outPath)
	if outPath == "" {
		return cliErrorf("cli: --out is required")
	}
	if opts.allProfiles && cmd.Flags().Changed(profileFlagName) {
		return withCommandExitCode(1, cliErrorf("cli: --profile and --all-profiles cannot be used together"))
	}
	if outPath != tasksArchiveStdoutPath && !opts.force {
		if _, err := os.Stat(filepath.Clean(outPath)); err == nil {
			return withCommandExitCode(1, cliErrorf("%s exists; pass --force to overwrite", outPath))
		}
	}
	db, exists, err := openOfflineTaskArchiveDB(cmd.Context(), deps)
	if err != nil {
		return err
	}
	if db != nil {
		defer func() {
			runErr = errors.Join(runErr, db.Close())
		}()
	}
	filter, err := resolveTaskArchiveExportFilter(cmd, deps, db, opts)
	if err != nil {
		return err
	}
	summary, err := writeTaskArchiveExportOutput(cmd, db, exists, filter, outPath, opts.force)
	if err != nil {
		return err
	}
	if outPath == tasksArchiveStdoutPath {
		return nil
	}
	receipt := tasksArchiveExportReceipt{
		Path:         outPath,
		TotalRecords: summary.TotalRecords,
		ByRecord:     summary.ByRecord,
	}
	return writeCommandOutput(cmd, tasksArchiveExportBundle(receipt))
}

func openOfflineTaskArchiveDB(ctx context.Context, deps commandDeps) (*sql.DB, bool, error) {
	homePaths, err := deps.resolveHome()
	if err != nil {
		return nil, false, err
	}
	dbPath := homePaths.DatabaseFile
	if err := store.RefuseLegacyDatabaseAtPath(ctx, dbPath, globaldb.MigrationStream()); err != nil {
		return nil, false, wrapLocalArchiveDBError(dbPath, err)
	}
	pending, plan, err := globaldb.UpgradeGatePending(ctx, dbPath)
	if err != nil {
		return nil, false, wrapLocalArchiveDBError(dbPath, err)
	}
	if pending {
		refusal := offlineArchiveUpgradeRefusal(deps, homePaths.DaemonLock, dbPath)
		return nil, false, wrapLocalArchiveDBError(dbPath, refusal)
	}
	if !plan.DatabaseExists || plan.Version == 0 {
		return nil, false, nil
	}
	db, err := store.OpenSQLiteReadPool(ctx, dbPath)
	if err != nil {
		return nil, false, wrapLocalArchiveDBError(dbPath, err)
	}
	return db, true, nil
}

func offlineArchiveUpgradeRefusal(deps commandDeps, lockPath string, dbPath string) error {
	if deps.inspectDaemonLock != nil {
		if owner, err := deps.inspectDaemonLock(lockPath); err == nil && owner.Held {
			return &store.SQLiteUpgradeError{
				Code:  store.SQLiteUpgradeInProgress,
				Path:  dbPath,
				Step:  "preflight",
				Cause: errors.New("database_upgrade_in_progress: try again when it finishes"),
			}
		}
	}
	return &store.SQLiteUpgradeError{
		Code:  store.SQLiteUpgradePending,
		Path:  dbPath,
		Step:  "preflight",
		Cause: errors.New("database_upgrade_pending: restart the daemon to finish the upgrade"),
	}
}

func wrapLocalArchiveDBError(dbPath string, err error) error {
	reportedPath := strings.TrimSpace(dbPath)
	if canonicalPath, pathErr := filepath.EvalSymlinks(reportedPath); pathErr == nil {
		reportedPath = canonicalPath
	}
	return &localDatabaseOpenError{
		Surface: tasksArchiveSurfaceName,
		Path:    reportedPath,
		Err:     err,
	}
}

func resolveTaskArchiveExportFilter(
	cmd *cobra.Command,
	deps commandDeps,
	db *sql.DB,
	opts tasksArchiveExportOptions,
) (globaldb.TaskArchiveExportFilter, error) {
	filter := globaldb.TaskArchiveExportFilter{AllProfiles: opts.allProfiles}
	if !opts.allProfiles {
		profileRef, err := commandProfileFlag(cmd)
		if err != nil {
			return globaldb.TaskArchiveExportFilter{}, wrapCLIError("cli: read profile flag", err)
		}
		profileRef = strings.TrimSpace(profileRef)
		if profileRef == "" && deps.getenv != nil {
			profileRef = strings.TrimSpace(deps.getenv(profileEnvName))
		}
		profileID, err := resolveOfflineArchiveProfileID(cmd.Context(), db, profileRef)
		if err != nil {
			return globaldb.TaskArchiveExportFilter{}, err
		}
		filter.ProfileID = profileID
	}
	if trimmedWorkspace := strings.TrimSpace(opts.workspaceRef); trimmedWorkspace != "" {
		workspaceID, err := resolveOfflineArchiveWorkspaceID(cmd.Context(), db, trimmedWorkspace)
		if err != nil {
			return globaldb.TaskArchiveExportFilter{}, err
		}
		filter.WorkspaceID = &workspaceID
	}
	return filter, nil
}

func resolveOfflineArchiveProfileID(ctx context.Context, db *sql.DB, ref string) (string, error) {
	trimmed := strings.TrimSpace(ref)
	if trimmed == "" {
		return store.DefaultProfileID, nil
	}
	if db == nil {
		if strings.EqualFold(trimmed, configDefaultKey) || trimmed == store.DefaultProfileID {
			return store.DefaultProfileID, nil
		}
		return "", withCommandExitCode(1, cliErrorf("cli: profile %q not found", trimmed))
	}
	var id string
	err := db.QueryRowContext(
		ctx,
		`SELECT id FROM profiles WHERE id = ? OR lower(name) = lower(?) LIMIT 1`,
		trimmed,
		trimmed,
	).Scan(&id)
	if err == nil {
		return strings.TrimSpace(id), nil
	}
	if errors.Is(err, sql.ErrNoRows) {
		if strings.EqualFold(trimmed, configDefaultKey) || trimmed == store.DefaultProfileID {
			return store.DefaultProfileID, nil
		}
		return "", withCommandExitCode(1, cliErrorf("cli: profile %q not found", trimmed))
	}
	return "", wrapCLIError("cli: resolve archive profile %q", err, trimmed)
}

func resolveOfflineArchiveWorkspaceID(ctx context.Context, db *sql.DB, ref string) (string, error) {
	trimmed := strings.TrimSpace(ref)
	if strings.EqualFold(trimmed, "@user") {
		return "", nil
	}
	if db == nil {
		return trimmed, nil
	}
	var id string
	err := db.QueryRowContext(
		ctx,
		`SELECT id FROM workspaces WHERE id = ? OR name = ? OR root_dir = ? LIMIT 1`,
		trimmed,
		trimmed,
		trimmed,
	).Scan(&id)
	if err == nil {
		return strings.TrimSpace(id), nil
	}
	if errors.Is(err, sql.ErrNoRows) {
		return trimmed, nil
	}
	return "", wrapCLIError("cli: resolve archive workspace %q", err, trimmed)
}

func writeTaskArchiveExportOutput(
	cmd *cobra.Command,
	db *sql.DB,
	dbExists bool,
	filter globaldb.TaskArchiveExportFilter,
	outPath string,
	force bool,
) (globaldb.TaskArchiveExportSummary, error) {
	exportTo := func(w io.Writer) (globaldb.TaskArchiveExportSummary, error) {
		if !dbExists || db == nil {
			return globaldb.TaskArchiveExportSummary{
				ByRecord: map[globaldb.TaskArchiveRecordKind]int64{},
			}, nil
		}
		return globaldb.ExportTaskArchiveJSONLFromDB(cmd.Context(), db, filter, w)
	}
	if outPath == tasksArchiveStdoutPath {
		return exportTo(cmd.OutOrStdout())
	}
	cleanPath := filepath.Clean(outPath)
	if !force {
		return writeTaskArchiveExclusiveFile(outPath, cleanPath, exportTo)
	}
	return writeTaskArchiveForceFile(cleanPath, exportTo)
}

func writeTaskArchiveExclusiveFile(
	displayPath string,
	cleanPath string,
	exportTo func(io.Writer) (globaldb.TaskArchiveExportSummary, error),
) (summary globaldb.TaskArchiveExportSummary, err error) {
	file, err := os.OpenFile(cleanPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			return globaldb.TaskArchiveExportSummary{}, withCommandExitCode(
				1,
				cliErrorf("%s exists; pass --force to overwrite", displayPath),
			)
		}
		return globaldb.TaskArchiveExportSummary{}, wrapCLIError("cli: create archive export file", err)
	}
	closed := false
	defer func() {
		if !closed {
			err = errors.Join(err, file.Close())
		}
		if err != nil {
			removeErr := os.Remove(cleanPath)
			if removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
				err = errors.Join(err, removeErr)
			}
		}
	}()
	summary, err = exportTo(file)
	if err != nil {
		return summary, err
	}
	if err := file.Sync(); err != nil {
		return summary, wrapCLIError("cli: sync archive export file", err)
	}
	closed = true
	if err := file.Close(); err != nil {
		return summary, wrapCLIError("cli: close archive export file", err)
	}
	return summary, nil
}

func writeTaskArchiveForceFile(
	cleanPath string,
	exportTo func(io.Writer) (globaldb.TaskArchiveExportSummary, error),
) (summary globaldb.TaskArchiveExportSummary, err error) {
	dir := filepath.Dir(cleanPath)
	tmpFile, err := os.CreateTemp(dir, ".compozy-tasks-archive-*.tmp")
	if err != nil {
		return globaldb.TaskArchiveExportSummary{}, wrapCLIError("cli: create temp archive export file", err)
	}
	tmpPath := tmpFile.Name()
	closed := false
	renamed := false
	defer func() {
		if !closed {
			err = errors.Join(err, tmpFile.Close())
		}
		if !renamed {
			removeErr := os.Remove(tmpPath)
			if removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
				err = errors.Join(err, removeErr)
			}
		}
	}()
	summary, err = exportTo(tmpFile)
	if err != nil {
		return summary, err
	}
	if err := tmpFile.Sync(); err != nil {
		return summary, wrapCLIError("cli: sync temp archive export file", err)
	}
	closed = true
	if err := tmpFile.Close(); err != nil {
		return summary, wrapCLIError("cli: close temp archive export file", err)
	}
	if err := os.Rename(tmpPath, cleanPath); err != nil {
		return summary, wrapCLIError("cli: publish archive export file", err)
	}
	renamed = true
	return summary, nil
}

func tasksArchiveExportBundle(receipt tasksArchiveExportReceipt) outputBundle {
	return outputBundle{
		jsonValue: receipt,
		jsonl: func(cmd *cobra.Command) error {
			return writeJSONLineWithoutWorkspaceResolution(cmd, receipt)
		},
		human: func() (string, error) {
			if receipt.TotalRecords == 1 && usePortuguese() {
				return fmt.Sprintf(humanLabel("Exported 1 record to %s"), receipt.Path), nil
			}
			return fmt.Sprintf(
				humanLabel("Exported %s records to %s"),
				humanNumber(receipt.TotalRecords),
				receipt.Path,
			), nil
		},
		toon: func() (string, error) {
			return renderToonObject(
				"tasks_archive_export",
				[]string{cliPathKey, "total_records"},
				[]string{receipt.Path, strconv.FormatInt(receipt.TotalRecords, 10)},
			), nil
		},
	}
}
