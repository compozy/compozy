package cli

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/firsttask"
	"github.com/compozy/compozy/internal/store"
	"github.com/spf13/cobra"
)

const (
	firstTaskPath    = "/api/first-tasks"
	firstTaskRunVerb = "run"
)

type firstTaskClient interface {
	doJSONWithWait(context.Context, time.Duration, string, string, url.Values, any, any) error
}

var _ firstTaskClient = (*daemonClient)(nil)

type firstTaskFlags struct {
	workspace, provider, key string
	yes                      bool
}

func newFirstTaskCommand(deps commandDeps) *cobra.Command {
	root := &cobra.Command{Use: "first-task", Short: "Run a first task without a prompt"}
	for _, spec := range []struct {
		use, short string
		args       cobra.PositionalArgs
	}{
		{cliListVerb, "Preview first tasks and their inputs", cobra.NoArgs},
		{"run <task-id>", "Run a task after confirmation", cobra.ExactArgs(1)},
		{"show <run-id>", "Show the first task result", cobra.ExactArgs(1)},
		{"cancel <run-id>", "Cancel a first task", cobra.ExactArgs(1)},
		{"routine <run-id>", "Suggest a routine from a completed first task", cobra.ExactArgs(1)},
	} {
		flags := firstTaskFlags{}
		cmd := &cobra.Command{Use: spec.use, Short: spec.short, Args: spec.args,
			RunE: func(cmd *cobra.Command, args []string) error { return flags.execute(cmd, deps, args) }}
		cmd.Flags().StringVar(&flags.workspace, "workspace", "", "Project name, project ID or @user for pasted text")
		if cmd.Name() == cliListVerb || cmd.Name() == firstTaskRunVerb {
			cmd.Flags().StringVar(&flags.provider, "provider", "", "Provider for the first task")
		}
		if cmd.Name() == firstTaskRunVerb {
			cmd.Flags().BoolVar(&flags.yes, "yes", false, "Confirm the preview and provider credit use")
			cmd.Flags().StringVar(&flags.key, "idempotency-key", "", "Repeat a request with the same key")
		}
		root.AddCommand(cmd)
	}
	return root
}

func (f *firstTaskFlags) execute(cmd *cobra.Command, deps commandDeps, args []string) error {
	if deps.getenv(agentidentity.EnvSessionID) != "" || deps.getenv(agentidentity.EnvAgent) != "" {
		return cliErrorf("Only a person can use first tasks.")
	}
	if strings.TrimSpace(f.workspace) == "" {
		return cliErrorf("Use --workspace with a project or @user.")
	}
	client, err := clientFromDeps(deps)
	if err != nil {
		return err
	}
	transport, ok := client.(firstTaskClient)
	if !ok {
		return cliErrorf("First tasks are unavailable.")
	}
	q := url.Values{"workspace": {f.workspace}}
	if f.provider != "" {
		q.Set("provider", f.provider)
	}
	if usePortuguese() {
		q.Set("locale", cliPortuguese)
	}
	ctx := withClientAgentShell(cmd.Context(), deps)
	switch cmd.Name() {
	case cliListVerb, firstTaskRunVerb:
		var catalog contract.FirstTaskCatalog
		if err := transport.doJSONWithWait(ctx, 0, http.MethodGet, firstTaskPath, q, nil, &catalog); err != nil {
			return err
		}
		if cmd.Name() == cliListVerb {
			var lines []string
			for _, task := range catalog.Tasks {
				lines = append(
					lines,
					strings.TrimSpace(task.ID+"  "+task.Title+"  "+strings.Join(task.Reads, ", ")+"  "+task.Notice),
				)
			}
			header := catalog.Provider + " / " + catalog.Model + "\n" + catalog.CreditNotice
			if !catalog.ReadOnlySupported {
				header += "\nread_only_unsupported  " + strings.Join(catalog.AlternateProviders, ", ")
			}
			return writeFirstTask(cmd, catalog, header+"\n"+strings.Join(lines, "\n"))
		}
		if !catalog.ReadOnlySupported {
			return cliErrorf("read_only_unsupported. Select another configured provider with --provider.")
		}
		return f.run(ctx, cmd, deps, transport, &catalog, args[0], q.Get("locale"))
	}
	path := firstTaskPath + "/runs/" + url.PathEscape(args[0])
	method := http.MethodGet
	if cmd.Name() == "routine" {
		var response contract.AutomationSuggestionResponse
		if err := transport.doJSONWithWait(ctx, 0, http.MethodPost, path+"/routine", q, nil, &response); err != nil {
			return err
		}
		return writeFirstTask(cmd, response, response.Suggestion.ID+"  "+string(response.Suggestion.Status))
	}
	if cmd.Name() == "cancel" {
		method, path = http.MethodPost, path+"/cancel"
	}
	var run contract.FirstTaskRun
	if err := transport.doJSONWithWait(ctx, 0, method, path, q, nil, &run); err != nil {
		return err
	}
	return writeFirstTaskRun(cmd, &run)
}

func (f *firstTaskFlags) run(ctx context.Context, cmd *cobra.Command, deps commandDeps, client firstTaskClient,
	catalog *contract.FirstTaskCatalog, id, locale string) error {
	for _, task := range catalog.Tasks {
		if task.ID != id {
			continue
		}
		if task.Notice != "" {
			cmd.PrintErrln(task.Notice)
		}
		if task.PreviewID == "" {
			return firsttask.ErrInvalid
		}
		if _, err := fmt.Fprintf(
			cmd.ErrOrStderr(),
			"%s — %s / %s\n%s\n%s\n",
			task.Title,
			catalog.Provider,
			catalog.Model,
			strings.Join(task.Reads, ", "),
			catalog.CreditNotice,
		); err != nil {
			return err
		}
		req := contract.StartFirstTaskRequest{Workspace: catalog.Workspace, TaskID: id, Provider: catalog.Provider,
			Model: catalog.Model, PreviewID: task.PreviewID, Key: f.key, Locale: locale}
		if !f.yes {
			if deps.inputIsTerminal == nil || !deps.inputIsTerminal(cmd.InOrStdin()) {
				return cliErrorf("Review the preview and confirm with --yes.")
			}
			cmd.PrintErr(commandLabel(cmd, "Run this task? [y/N] "))
			answer, err := readPromptLine(ctx, cmd.InOrStdin(), cmd.ErrOrStderr(), "cli: read confirmation")
			if err != nil {
				return err
			}
			if !promptYes(strings.ToLower(strings.TrimSpace(answer))) {
				return cliErrorf("The task did not start.")
			}
		}
		if task.Input == "text" {
			cmd.PrintErrln(commandLabel(cmd, "Paste text on standard input. End the input with EOF."))
			data, err := io.ReadAll(io.LimitReader(cmd.InOrStdin(), 80001))
			if err != nil {
				return err
			}
			if !utf8.Valid(data) || utf8.RuneCount(data) > 20000 {
				return cliErrorf("Use up to 20,000 characters.")
			}
			req.Input = string(data)
		}
		if req.Key == "" {
			key, err := store.NewID("first")
			if err != nil {
				return err
			}
			req.Key = key
		}
		var run contract.FirstTaskRun
		err := client.doJSONWithWait(ctx, 3*time.Minute, http.MethodPost, firstTaskPath+"/runs", nil, &req, &run)
		if err != nil {
			return err
		}
		return writeFirstTaskRun(cmd, &run)
	}
	return cliErrorf("Select a task from the current preview.")
}

func writeFirstTaskRun(cmd *cobra.Command, run *contract.FirstTaskRun) error {
	summary := run.ID + "  " + run.State + "  " + run.FailureCode
	if len(run.Reads) > 0 {
		summary += "\n" + strings.Join(run.Reads, ", ")
	}
	return writeFirstTask(cmd, run, strings.TrimSpace(summary+"\n"+run.Result))
}

func writeFirstTask(cmd *cobra.Command, value any, summary string) error {
	return writeCommandOutput(cmd, outputBundle{
		jsonValue: value,
		jsonl:     func(cmd *cobra.Command) error { return writeJSONLineWithoutWorkspaceResolution(cmd, value) },
		human:     func() (string, error) { return summary, nil },
		toon: func() (string, error) {
			return renderToonObject("result", []string{cliOutputMessageKey}, []string{summary}), nil
		},
	})
}
