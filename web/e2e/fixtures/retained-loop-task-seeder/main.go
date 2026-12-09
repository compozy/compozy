package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/store/globaldb"
)

type options struct {
	homeDir     string
	profileID   string
	workspaceID string
	taskID      string
	runID       string
	loopRunID   string
}

func main() {
	if err := run(context.Background(), os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) (err error) {
	options, err := parseOptions(args)
	if err != nil {
		return err
	}
	homePaths, err := compozyconfig.ResolveHomePathsFrom(options.homeDir)
	if err != nil {
		return fmt.Errorf("resolve isolated home: %w", err)
	}
	store, err := globaldb.OpenGlobalDB(ctx, homePaths.DatabaseFile)
	if err != nil {
		return fmt.Errorf("open isolated global database: %w", err)
	}
	defer func() {
		err = errors.Join(err, store.Close(ctx))
	}()

	now := time.Now().UTC()
	nowText := now.Format(time.RFC3339Nano)
	metadata, err := json.Marshal(map[string]string{"loop_run_id": options.loopRunID})
	if err != nil {
		return fmt.Errorf("encode retained loop execution metadata: %w", err)
	}
	if _, err := store.DB().ExecContext(
		ctx,
		`INSERT OR IGNORE INTO loop_runs
			(id, profile_id, workspace_id, loop_name, status, last_progress_at, inputs_json)
		 VALUES (?, ?, ?, 'retained-fixture', 'done', ?, '{}')`,
		options.loopRunID,
		options.profileID,
		options.workspaceID,
		nowText,
	); err != nil {
		return fmt.Errorf("create retained loop run: %w", err)
	}
	if _, err := store.DB().ExecContext(
		ctx,
		`INSERT INTO loop_executions
			(id, profile_id, workspace_id, loop_run_id, kind, generation, node_id, item_index,
			 attempt, cell_epoch, status, origin_kind, origin_ref, metadata_json, queued_at, ended_at)
		 VALUES (?, ?, ?, ?, 'worker', 1, 'work', 0, 1, 0, 'completed', 'daemon', 'retention-fixture', ?, ?, ?)`,
		options.runID,
		options.profileID,
		options.workspaceID,
		options.loopRunID,
		string(metadata),
		nowText,
		nowText,
	); err != nil {
		return fmt.Errorf("create retained loop execution: %w", err)
	}
	return nil
}

func parseOptions(args []string) (options, error) {
	flags := flag.NewFlagSet("retained-loop-task-seeder", flag.ContinueOnError)
	flags.SetOutput(os.Stderr)
	var parsed options
	flags.StringVar(&parsed.homeDir, "home", "", "isolated CompozyOS home")
	flags.StringVar(&parsed.profileID, "profile", "", "owning profile id")
	flags.StringVar(&parsed.workspaceID, "workspace", "", "workspace id")
	flags.StringVar(&parsed.taskID, "task", "", "task id")
	flags.StringVar(&parsed.runID, "run", "", "task run id")
	flags.StringVar(&parsed.loopRunID, "loop-run", "", "retained Loop run id")
	if err := flags.Parse(args); err != nil {
		return options{}, err
	}
	if strings.TrimSpace(parsed.homeDir) == "" || strings.TrimSpace(parsed.profileID) == "" ||
		strings.TrimSpace(parsed.workspaceID) == "" ||
		strings.TrimSpace(parsed.runID) == "" ||
		strings.TrimSpace(parsed.loopRunID) == "" {
		return options{}, errors.New(
			"retained Loop execution seeder requires home, profile, workspace, run, and loop-run",
		)
	}
	return parsed, nil
}
