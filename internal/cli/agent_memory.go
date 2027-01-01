package cli

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/spf13/cobra"
)

func newAgentMemoryCommand(deps commandDeps) *cobra.Command {
	cmd := &cobra.Command{Use: "memory", Short: "Inspect and manage agent memory (experimental)"}
	for _, operation := range []string{
		loopInspectKey,
		agentMemoryArchiveOperation,
		agentMemoryEditOperation,
		agentMemoryForgetOperation,
		agentMemoryAddOperation,
		agentMemoryReplaceOperation,
		cliRemoveAction,
		terminalStreamModeWrite,
		cliValidateVerb,
		agentMemorySearchOperation,
		agentMemoryHistoryOperation,
		agentMemoryChangesOperation,
		agentMemoryUndoOperation,
		agentMemoryRollbackOperation,
	} {
		cmd.AddCommand(newAgentMemoryOperation(deps, operation))
	}
	return cmd
}

func agentMemoryUsage(operation string) (string, string, int) {
	count := 1
	use := operation + " <agent>"
	short := strings.ToUpper(operation[:1]) + operation[1:] + " agent memory"
	switch operation {
	case agentMemoryChangesOperation:
		short = "List the last 200 memory changes"
	case agentMemoryUndoOperation:
		short = "Undo one memory change (operator only)"
		count = 2
		use += " <change-id>"
	case agentMemoryArchiveOperation:
		short = "Read archived agent memory"
	case agentMemoryEditOperation:
		short = "Edit a memory note by digest"
		count = 3
		use += " <entry-digest> <text>"
	case agentMemoryForgetOperation:
		short = "Forget a memory note by digest"
		count = 2
		use += " <entry-digest>"
	case agentMemoryAddOperation:
		count = 2
		use += " <text>"
	case agentMemoryReplaceOperation:
		count = 3
		use += " <match> <text>"
	case cliRemoveAction:
		count = 2
		use += " <match>"
	case agentMemorySearchOperation:
		count = 2
		use += " <query>"
	case agentMemoryRollbackOperation:
		count = 2
		use += " <revision>"
	}
	return use, short, count
}

func newAgentMemoryOperation(deps commandDeps, operation string) *cobra.Command {
	var options agentMemoryOptions
	use, short, count := agentMemoryUsage(operation)
	cmd := &cobra.Command{
		Use:   use,
		Short: short,
		Args: func(cmd *cobra.Command, args []string) error {
			if err := cobra.ExactArgs(count)(cmd, args); err != nil {
				return err
			}
			for _, arg := range args {
				if strings.TrimSpace(arg) == "" {
					return cliErrorf("memory arguments cannot be blank")
				}
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := clientFromDeps(deps)
			if err != nil {
				return err
			}
			ctx := withClientAgentShell(cmd.Context(), deps)
			cmd.SetContext(withClientAgentCredentials(ctx, agentCredentialsFromEnv(deps)))
			query, err := agentQueryFromCommand(cmd, deps, client)
			if err != nil {
				return err
			}
			body, err := options.requestBody(cmd, client, query, operation, args)
			if err != nil {
				return err
			}
			result, err := client.AgentMemory(cmd.Context(), args[0], query, operation, body)
			if err != nil {
				return err
			}
			return writeCommandOutput(cmd, agentMemoryBundle(operation, result))
		},
	}
	options.bindFlags(cmd, operation)
	return cmd
}

type agentMemoryOptions struct {
	input           authoredBodyInput
	until           string
	kind            string
	expectedDigest  string
	includeSessions bool
}

func (options *agentMemoryOptions) bindFlags(cmd *cobra.Command, operation string) {
	addWorkspaceFlag(cmd)
	switch operation {
	case agentMemoryAddOperation:
		cmd.Flags().StringVar(&options.until, "until", "", "Optional expiry date (YYYY-MM-DD)")
		cmd.Flags().StringVar(&options.kind, "kind", "",
			"Entry kind: note (default) or rule. A rule is an operator instruction that binds the agent every turn")
	case agentMemorySearchOperation:
		cmd.Flags().
			BoolVar(&options.includeSessions, "include-sessions", false, "Include accessible session transcripts")
	case terminalStreamModeWrite, cliValidateVerb:
		addAuthoredBodyFlags(cmd, &options.input)
	}
	if operation == terminalStreamModeWrite {
		cmd.Flags().StringVar(&options.expectedDigest, "expected-digest", "", "Digest returned by inspect")
	}
}

func agentMemoryBundle(operation string, raw json.RawMessage) outputBundle {
	render := func(format OutputFormat) (string, error) {
		switch operation {
		case loopInspectKey, agentMemoryArchiveOperation:
			var doc contract.AgentMemoryDocument
			if err := json.Unmarshal(raw, &doc); err != nil {
				return "", err
			}
			return agentMemoryDocumentText(doc, format), nil
		case agentMemorySearchOperation:
			var result struct {
				Results []contract.AgentMemorySearchResult `json:"results"`
			}
			if err := json.Unmarshal(raw, &result); err != nil {
				return "", err
			}
			rows := make([]string, 0, len(result.Results))
			for _, item := range result.Results {
				rows = append(rows, fmt.Sprintf("%s:%d %s", item.File, item.Line, item.Text))
			}
			return strings.Join(rows, "\n"), nil
		case agentMemoryChangesOperation:
			return agentMemoryChangesText(raw, format)
		case agentMemoryHistoryOperation:
			var result struct {
				Revisions []contract.AgentMemoryRevision `json:"revisions"`
			}
			if err := json.Unmarshal(raw, &result); err != nil {
				return "", err
			}
			rows := make([]string, 0, len(result.Revisions))
			for _, item := range result.Revisions {
				rows = append(rows, item.ID)
			}
			return strings.Join(rows, "\n"), nil
		case cliValidateVerb:
			return string(raw), nil
		default:
			return format.label("Saved agent memory."), nil
		}
	}
	return outputBundle{
		jsonValue: raw,
		human:     func() (string, error) { return render(OutputHuman) },
		toon:      func() (string, error) { return render(OutputToon) },
	}
}

func agentMemoryDocumentText(doc contract.AgentMemoryDocument, format OutputFormat) string {
	limit := fmt.Sprintf("%d lines", doc.Budget.MaxLines)
	usedKiB := fmt.Sprintf("%.1f", float64(doc.Budget.Bytes)/1024)
	maxKiB := fmt.Sprintf("%.0f", float64(doc.Budget.MaxBytes)/1024)
	if format == OutputHuman && usePortuguese() {
		limit = humanQuantity(int64(doc.Budget.MaxLines), "1 line", "%s lines")
		usedKiB, maxKiB = portugueseAmount(usedKiB), portugueseAmount(maxKiB)
	}
	content := strings.TrimSuffix(doc.Content, "\n")
	if len(doc.Entries) != 0 {
		annotations := make(map[string]string, len(doc.Entries))
		for _, entry := range doc.Entries {
			line := entry.EntryDigest + " " + entry.Text
			if entry.Learned {
				line += " " + fmt.Sprintf(
					format.label("(learned from session %s, turn %s)"),
					entry.SessionID,
					entry.TurnID,
				)
			}
			annotations[entry.Text] = line
		}
		rows := strings.Split(content, "\n")
		for i, row := range rows {
			if label, ok := annotations[row]; ok {
				rows[i] = label
			}
		}
		content = strings.Join(rows, "\n")
	}
	return fmt.Sprintf(
		format.label("%s\nBudget: %s of %s · %s of %s KiB\nDigest: %s"),
		content, format.count(doc.Budget.Lines), limit, usedKiB, maxKiB, doc.Digest,
	)
}

func (options agentMemoryOptions) requestBody(
	cmd *cobra.Command,
	client DaemonClient,
	query AgentQuery,
	operation string,
	args []string,
) (any, error) {
	var body any
	switch operation {
	case agentMemoryUndoOperation:
		body = args[1]
	case agentMemoryEditOperation, agentMemoryForgetOperation:
		mutation := agentMemoryEntryMutation{digest: args[1]}
		if operation == agentMemoryEditOperation {
			mutation.edit = &contract.AgentMemoryEditRequest{Text: args[2]}
		}
		body = mutation
	case agentMemoryAddOperation:
		body = contract.AgentMemoryAddRequest{Text: args[1], Until: options.until, Kind: options.kind}
	case agentMemoryReplaceOperation:
		body = contract.AgentMemoryReplaceRequest{Match: args[1], Text: args[2]}
	case cliRemoveAction:
		body = contract.AgentMemoryRemoveRequest{Match: args[1]}
	case agentMemorySearchOperation:
		body = contract.AgentMemorySearchRequest{Query: args[1], IncludeSessions: options.includeSessions}
	case agentMemoryRollbackOperation:
		body = contract.AgentMemoryRollbackRequest{Revision: args[1]}
	case terminalStreamModeWrite, cliValidateVerb:
		content, err := readAuthoredBody(cmd, options.input, operation == terminalStreamModeWrite)
		if err != nil {
			return nil, err
		}
		if operation == terminalStreamModeWrite {
			if !cmd.Flags().Changed("expected-digest") {
				return nil, cliErrorf("--expected-digest is required; inspect memory before writing")
			}
			body = contract.AgentMemoryWriteRequest{Content: content, ExpectedDigest: options.expectedDigest}
		} else {
			if !cmd.Flags().Changed("file") && !options.input.stdin {
				current, err := client.AgentMemory(cmd.Context(), args[0], query, loopInspectKey, nil)
				if err != nil {
					return nil, err
				}
				var doc contract.AgentMemoryDocument
				if err := json.Unmarshal(current, &doc); err != nil {
					return nil, err
				}
				content = doc.Content
			}
			body = contract.AgentMemoryValidateRequest{Content: content}
		}
	}
	return body, nil
}

type agentMemoryEntryMutation struct {
	digest string
	edit   *contract.AgentMemoryEditRequest
}

const (
	agentMemoryArchiveOperation  = "archive"
	agentMemoryEditOperation     = "edit"
	agentMemoryForgetOperation   = "forget"
	agentMemoryAddOperation      = "add"
	agentMemoryReplaceOperation  = "replace"
	agentMemorySearchOperation   = "search"
	agentMemoryChangesOperation  = "changes"
	agentMemoryUndoOperation     = "undo"
	agentMemoryHistoryOperation  = "history"
	agentMemoryRollbackOperation = "rollback"
	agentMemoryEntriesPath       = "/entries"
	agentMemoryChangesPath       = "/changes"
	agentMemoryOperator          = "operator"
)

func agentMemoryChangesText(raw json.RawMessage, format OutputFormat) (string, error) {
	var result contract.AgentMemoryChangesResponse
	if err := json.Unmarshal(raw, &result); err != nil {
		return "", err
	}
	heading := "ID\tWHEN\tWHO\tCHANGE"
	date := "2006-01-02 15:04"
	if format == OutputHuman && usePortuguese() {
		heading = "ID\tQUANDO\tQUEM\tALTERAÇÃO"
		date = "02/01/2006 15:04"
	}
	rows := []string{heading}
	for i := range result.Changes {
		c := &result.Changes[i]
		who, kind := c.Author, c.Kind
		if format == OutputHuman && usePortuguese() {
			switch who {
			case agentMemoryOperator:
				who = "operador"
			case agentAgentKey:
				who = "agente"
			}
			kind = map[string]string{
				agentMemoryEditOperation:     "edição",
				cliRemoveAction:              "remoção",
				"merge":                      "junção",
				agentMemoryAddOperation:      "adição",
				agentMemoryArchiveOperation:  "arquivamento",
				agentMemoryRollbackOperation: "restauração",
				agentMemoryUndoOperation:     "reversão",
			}[kind]
		}
		rows = append(rows, strings.Join([]string{c.ID, time.UnixMilli(c.CreatedAt).Format(date), who, kind}, "\t"))
		for _, line := range c.Before {
			rows = append(rows, "  - "+line)
		}
		for _, line := range c.After {
			rows = append(rows, "  + "+line)
		}
		for _, line := range c.ArchiveBefore {
			rows = append(rows, "  - archive.md "+line)
		}
		for _, line := range c.ArchiveAfter {
			rows = append(rows, "  + archive.md "+line)
		}
	}
	return strings.Join(rows, "\n"), nil
}
