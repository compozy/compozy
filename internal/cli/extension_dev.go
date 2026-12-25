package cli

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	extensionpkg "github.com/compozy/compozy/internal/extension"
	"github.com/compozy/compozy/internal/filesnap"
	"github.com/spf13/cobra"
)

type extensionDevClient interface {
	workspaceLookupClient
	DevExtension(context.Context, string, DevLinkExtensionRequest) (ExtensionRecord, error)
	ReloadDevExtension(context.Context, string, string, ReloadExtensionRequest) (ExtensionRecord, error)
	ExtensionLogs(context.Context, string, string, int64, string) (ExtensionLogsRecord, error)
	StreamExtensionLogs(context.Context, string, string, int64, string, SSEHandler) error
	RemoveDevExtension(context.Context, string, string) (ManagedExtensionRemoveRecord, error)
}

func newExtensionDevCommand(deps commandDeps) *cobra.Command {
	var workspaceRef string
	var watch bool
	command := &cobra.Command{
		Use:   "dev [directory]",
		Short: "Build and link an extension to the current workspace",
		Args:  optionalDirectoryArg,
		RunE: func(cmd *cobra.Command, args []string) error {
			client, workspace, sourceDir, err := resolveExtensionDevContext(cmd, deps, workspaceRef, args)
			if err != nil {
				return err
			}
			result, err := extensionpkg.PrepareDevelopmentGeneration(cmd.Context(), sourceDir)
			if err != nil {
				return err
			}
			item, err := client.DevExtension(cmd.Context(), workspace.ID, DevLinkExtensionRequest{
				OriginPath:     sourceDir,
				GenerationHash: result.GenerationHash,
			})
			if err != nil {
				return err
			}
			if err := writeCommandOutput(cmd, extensionSuccessBundle(extensionDevVerb, &item)); err != nil {
				return err
			}
			if !watch {
				return nil
			}
			return watchExtensionSource(cmd, deps, client, workspace.ID, item.Name, sourceDir)
		},
	}
	command.Flags().StringVar(&workspaceRef, workspaceFlagName, "", "Override workspace context")
	command.Flags().BoolVar(&watch, "watch", false, "Build and reload when source files change")
	return command
}

func newExtensionReloadCommand(deps commandDeps) *cobra.Command {
	var workspaceRef string
	command := &cobra.Command{
		Use:   "reload <name> [directory]",
		Short: "Build and atomically reload a dev-linked extension",
		Args: func(_ *cobra.Command, args []string) error {
			if len(args) < 1 || len(args) > 2 || strings.TrimSpace(args[0]) == "" {
				return cliErrorf("cli: reload requires a name and optional directory")
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			directoryArgs := args[1:]
			client, workspace, sourceDir, err := resolveExtensionDevContext(
				cmd,
				deps,
				workspaceRef,
				directoryArgs,
			)
			if err != nil {
				return err
			}
			result, err := extensionpkg.PrepareDevelopmentGeneration(cmd.Context(), sourceDir)
			if err != nil {
				return err
			}
			item, err := client.ReloadDevExtension(
				cmd.Context(),
				workspace.ID,
				args[0],
				ReloadExtensionRequest{
					GenerationHash: result.GenerationHash,
				},
			)
			if err != nil {
				return err
			}
			return writeCommandOutput(cmd, extensionSuccessBundle(extensionReloadVerb, &item))
		},
	}
	command.Flags().StringVar(&workspaceRef, workspaceFlagName, "", "Override workspace context")
	return command
}

func newExtensionLogsCommand(deps commandDeps) *cobra.Command {
	var workspaceRef string
	var follow bool
	var global bool
	var after int64
	var streamEpoch string
	command := &cobra.Command{
		Use:   "logs <name>",
		Short: "Read redacted logs for one extension instance",
		Args:  exactOneNonBlankArg(),
		RunE: func(cmd *cobra.Command, args []string) error {
			if after > 0 && strings.TrimSpace(streamEpoch) == "" {
				return cliErrorf("cli: --stream-epoch is required with --after")
			}
			client, err := requireExtensionDevClient(cmd.Context(), deps)
			if err != nil {
				return err
			}
			workspace := ""
			if !global {
				workspace, err = resolveCLIWorkspaceRouteRef(cmd, deps, client, workspaceRef)
				if err != nil {
					return err
				}
			} else if strings.TrimSpace(workspaceRef) != "" {
				return cliErrorf("cli: --global and --workspace are mutually exclusive")
			}
			if follow {
				return streamExtensionLogs(cmd, client, deps.pollInterval, extensionLogsPosition{
					workspace: workspace, name: args[0], after: after, streamEpoch: streamEpoch,
				})
			}
			snapshot, err := client.ExtensionLogs(
				cmd.Context(), workspace, args[0], after, streamEpoch,
			)
			if err != nil {
				return err
			}
			return writeCommandOutput(cmd, extensionLogsBundle(snapshot))
		},
	}
	command.Flags().StringVar(&workspaceRef, workspaceFlagName, "", "Override workspace context")
	command.Flags().BoolVar(&follow, "follow", false, "Stream new log entries")
	command.Flags().BoolVar(&global, "global", false, "Read the published global instance")
	command.Flags().Int64Var(&after, "after", 0, "Read entries after this sequence")
	command.Flags().StringVar(&streamEpoch, "stream-epoch", "", "Ring identity returned by an earlier log read")
	return command
}

func resolveExtensionDevContext(
	cmd *cobra.Command,
	deps commandDeps,
	workspaceRef string,
	directoryArgs []string,
) (extensionDevClient, workspaceResolution, string, error) {
	client, err := requireExtensionDevClient(cmd.Context(), deps)
	if err != nil {
		return nil, workspaceResolution{}, "", err
	}
	workspace, err := resolveCommandWorkspace(
		cmd.Context(),
		cmd,
		deps,
		client,
		workspaceResolutionRequest{FlagRef: workspaceRef},
	)
	if err != nil {
		return nil, workspaceResolution{}, "", err
	}
	sourceDir, err := extensionAuthoringDirectory(deps, directoryArgs)
	if err != nil {
		return nil, workspaceResolution{}, "", err
	}
	absSource, err := filepath.Abs(sourceDir)
	if err != nil {
		return nil, workspaceResolution{}, "", wrapCLIError("cli: resolve extension source", err)
	}
	return client, workspace, absSource, nil
}

func requireExtensionDevClient(ctx context.Context, deps commandDeps) (extensionDevClient, error) {
	client, err := requireExtensionDaemonClient(ctx, deps)
	if err != nil {
		return nil, err
	}
	dev, ok := client.(extensionDevClient)
	if !ok {
		return nil, cliErrorf("cli: daemon client does not support extension development")
	}
	return dev, nil
}

func watchExtensionSource(
	cmd *cobra.Command,
	deps commandDeps,
	client extensionDevClient,
	workspaceID string,
	name string,
	sourceDir string,
) error {
	previous, err := snapshotExtensionSource(cmd.Context(), sourceDir)
	if err != nil {
		return err
	}
	cfg, err := deps.loadConfig()
	if err != nil {
		return err
	}
	interval := cfg.Extensions.Dev.WatchInterval
	if interval <= 0 {
		return cliErrorf("cli: extensions.dev.watch_interval must be positive")
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-cmd.Context().Done():
			return cmd.Context().Err()
		case <-ticker.C:
			current, snapshotErr := snapshotExtensionSource(cmd.Context(), sourceDir)
			if snapshotErr != nil {
				return snapshotErr
			}
			if filesnap.Equal(previous, current) {
				continue
			}
			result, buildErr := extensionpkg.PrepareDevelopmentGeneration(cmd.Context(), sourceDir)
			if buildErr != nil {
				return buildErr
			}
			item, reloadErr := client.ReloadDevExtension(
				cmd.Context(),
				workspaceID,
				name,
				ReloadExtensionRequest{GenerationHash: result.GenerationHash},
			)
			if reloadErr != nil {
				return reloadErr
			}
			bundle := extensionSuccessBundle(extensionReloadVerb, &item)
			if outputErr := writeCommandOutput(cmd, bundle); outputErr != nil {
				return outputErr
			}
			previous = current
		}
	}
}

func snapshotExtensionSource(ctx context.Context, root string) (map[string]filesnap.Snapshot, error) {
	snapshots := map[string]filesnap.Snapshot{}
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if entry.IsDir() && path != root {
			switch entry.Name() {
			case ".git", "dist", nodeModulesDirectoryName:
				return filepath.SkipDir
			}
		}
		if entry.IsDir() {
			return nil
		}
		snapshot, err := filesnap.FromPath(path)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return nil
			}
			return err
		}
		snapshots[path] = snapshot
		return nil
	})
	if err != nil {
		return nil, wrapCLIError("cli: snapshot extension source %q", err, root)
	}
	return snapshots, nil
}

type extensionLogsPosition struct {
	workspace   string
	name        string
	after       int64
	streamEpoch string
}

func streamExtensionLogs(
	cmd *cobra.Command,
	client extensionDevClient,
	pollInterval time.Duration,
	position extensionLogsPosition,
) error {
	open := func(handler SSEHandler) error {
		return client.StreamExtensionLogs(
			cmd.Context(), position.workspace, position.name, position.after, position.streamEpoch, handler,
		)
	}
	return followStream(cmd, pollInterval, open, func(event SSEEvent) error {
		var snapshot ExtensionLogsRecord
		var output outputBundle
		switch event.Event {
		case extensionLogResetEventName:
			if err := json.Unmarshal(event.Data, &snapshot); err != nil {
				return wrapCLIError("cli: decode extension log reset event", err)
			}
			position.after = 0
			output = extensionLogResetBundle(snapshot)
		case extensionLogEventName:
			var entry ExtensionLogRecord
			if err := json.Unmarshal(event.Data, &entry); err != nil {
				return wrapCLIError("cli: decode extension log event", err)
			}
			snapshot = ExtensionLogsRecord{Logs: []ExtensionLogRecord{entry}, StreamEpoch: entry.StreamEpoch}
			output = extensionLogsBundle(snapshot)
		default:
			return nil
		}
		if err := writeCommandOutput(cmd, output); err != nil {
			return err
		}
		position.streamEpoch = cmp.Or(snapshot.StreamEpoch, position.streamEpoch)
		for _, entry := range snapshot.Logs {
			position.after = max(position.after, entry.Sequence)
		}
		return nil
	})
}
