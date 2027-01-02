package session

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/agentoutput"
	"github.com/compozy/compozy/internal/fileutil"
	"github.com/compozy/compozy/internal/sessioncheckpoint"
	"github.com/compozy/compozy/internal/store"
)

var outputPath = regexp.MustCompile("`([^`\\n]+)`|\\[[^\\]\\n]*\\]\\(([^)\\n]+)\\)|([^\\s`,;()<>\\[\\]]+)")

var outputClaim = regexp.MustCompile(
	`(?i)(?:^|[.!?;]\s+)\s*[-*#> ]*(?:(?:i|we)(?: have|['’]ve)? |eu )?` +
		`(?:created|changed|saved|modified|updated|wrote|edited|criei|alterei|salvei|modifiquei|atualizei|escrevi|editei)\b` +
		`[ :*]+(?:(?:the|a|files?|reports?|arquivos?|relatórios?|o|um|em|to|as|in)[ :*]+)*`,
)
var outputSeparator = regexp.MustCompile(`(?i)^\s*(?:,\s*(?:(?:and|e)\s+)?|(?:and|e)\s+)$`)
var outputLine = regexp.MustCompile(`(?::\d+(?::\d+)?|#L\d+(?:-L?\d+)?)$`)

func namedOutput(root, raw string) string {
	raw = strings.TrimRight(raw, ".!?,:;")
	if strings.Contains(raw, "://") {
		return ""
	}
	path, err := url.PathUnescape(outputLine.ReplaceAllString(raw, ""))
	if err != nil || path == "" {
		return ""
	}
	path = filepath.FromSlash(path)
	if filepath.IsAbs(path) {
		path, err = filepath.Rel(root, path)
		if err != nil {
			return ""
		}
	}
	path = filepath.Clean(path)
	if !filepath.IsLocal(path) || path == "." || strings.Contains("/"+filepath.ToSlash(path)+"/", "/.git/") {
		return ""
	}
	return filepath.ToSlash(path)
}

func changedOutputPaths(checkpoint *store.SessionCheckpoint) (map[string]bool, error) {
	var changes []sessioncheckpoint.FileChange
	if checkpoint.ChangedFilesJSON != "" {
		if err := json.Unmarshal([]byte(checkpoint.ChangedFilesJSON), &changes); err != nil {
			return nil, fmt.Errorf("%w: %w", errTurnContent, err)
		}
	}
	changed := make(map[string]bool, len(changes))
	for _, f := range changes {
		if f.Action == sessioncheckpoint.FileActionCreated || f.Action == sessioncheckpoint.FileActionModified {
			changed[filepath.ToSlash(f.Path)] = true
		}
	}
	return changed, nil
}

func outputMatchPath(root, line string, match []int, claims map[int]bool, last int) string {
	start := match[0]
	if claims != nil && !claims[start] {
		if last < 0 || start-last > 64 || !outputSeparator.MatchString(line[last:start]) {
			return ""
		}
	}
	for i := 2; i < len(match); i += 2 {
		if match[i] >= 0 {
			return namedOutput(root, line[match[i]:match[i+1]])
		}
	}
	return ""
}

func deliveredFiles(
	ctx context.Context,
	root, reply string,
	checkpoint *store.SessionCheckpoint,
) ([]agentoutput.File, error) {
	var changed map[string]bool
	proof := agentoutput.Declared
	if checkpoint != nil {
		var err error
		changed, err = changedOutputPaths(checkpoint)
		if err != nil || len(changed) == 0 {
			return nil, err
		}
		proof = agentoutput.Proven
	}
	var files []agentoutput.File
	seen := map[string]bool{}
	for line := range strings.SplitSeq(reply, "\n") {
		var claims map[int]bool
		if checkpoint == nil {
			claims = make(map[int]bool)
			for _, claim := range outputClaim.FindAllStringIndex(line, -1) {
				claims[claim[1]] = true
			}
			if len(claims) == 0 {
				continue
			}
		}
		last := -1
		for _, match := range outputPath.FindAllStringSubmatchIndex(line, -1) {
			path := outputMatchPath(root, line, match, claims, last)
			if path == "" || seen[path] || checkpoint != nil && !changed[path] {
				continue
			}
			digest, size, err := fileutil.DeliveryDigest(ctx, root, filepath.FromSlash(path), nil)
			if err != nil {
				if ctx.Err() != nil {
					return nil, ctx.Err()
				}
				// A checkpoint still proves delivery if the file disappeared before the scan.
				if proof != agentoutput.Proven || !errors.Is(err, fs.ErrNotExist) {
					continue
				}
			}
			last = match[1]
			seen[path] = true
			files = append(files, agentoutput.File{Path: path, Digest: digest, Size: size, Proof: proof})
			if len(files) == agentoutput.MaxFiles {
				return files, nil
			}
		}
	}
	return files, nil
}

func (m *Manager) EnableAgentOutput(index agentoutput.Index) {
	m.AddTurnEndNotifier(func(_ context.Context, id PromptRunIdentity) {
		m.startTrackedPromptTask(func() { m.scanAgentOutput(index, id.SessionID) })
	})
	m.startTrackedPromptTask(func() { m.scanAgentOutput(index, "") })
}

func (m *Manager) scanAgentOutput(index agentoutput.Index, id string) {
	ctx, cancel := context.WithTimeout(m.fallbackLifecycleContext(), 2*time.Minute)
	defer cancel()
	after := ""
	for {
		positions, err := index.DeliveryPositions(ctx, id, after)
		if err != nil {
			m.logger.WarnContext(ctx, "Cannot read the delivery cursor", sessionIDFieldKey, id, errorFieldKey, err)
			return
		}
		if len(positions) == 0 {
			return
		}
		for _, pos := range positions {
			if err := m.scanDeliverySession(ctx, index, pos); err != nil {
				m.logger.WarnContext(
					ctx,
					"Cannot index the session deliveries",
					sessionIDFieldKey,
					pos.SessionID,
					errorFieldKey,
					err,
				)
			}
			after = pos.SessionID
		}
		if id != "" {
			return
		}
	}
}

func (m *Manager) scanDeliverySession(ctx context.Context, index agentoutput.Index, pos agentoutput.Position) error {
	for {
		events, err := m.Events(
			ctx,
			pos.SessionID,
			store.EventQuery{Type: acp.EventTypeDone, TopLevelOnly: true, Forward: true,
				AfterSequence: pos.Sequence, Since: pos.Since, Limit: 50},
		)
		if err != nil || len(events) == 0 {
			return err
		}
		for i := range events {
			e := &events[i]
			root, files, err := m.turnDeliveries(ctx, pos.SessionID, e.TurnID)
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if err != nil {
				// Keep the cursor before this turn. The next scan reads it again.
				if !errors.Is(err, errTurnContent) {
					return err
				}
				m.logger.WarnContext(ctx, "Cannot read the delivery evidence",
					sessionIDFieldKey, pos.SessionID, turnIDFieldKey, e.TurnID, errorFieldKey, err)
				root, files = "", nil
			}
			pos.Sequence = e.Sequence
			if err := index.SaveDeliveryFiles(ctx, pos, e.TurnID, root, e.Timestamp, files); err != nil {
				return err
			}
		}
	}
}

func (m *Manager) turnDeliveries(ctx context.Context, id, turnID string) (string, []agentoutput.File, error) {
	if turnID == "" {
		return "", nil, nil
	}
	if err := m.awaitTurnRecord(ctx, id); err != nil {
		return "", nil, err
	}
	result, err := m.TurnResult(ctx, id, turnID)
	if err != nil || result.Outcome != store.ReplyOutcomeCompleted || result.Text == "" {
		return "", nil, err
	}
	var checkpoint *store.SessionCheckpoint
	err = m.readCheckpoints(ctx, id, func(reader store.CheckpointReader) error {
		row, found, err := reader.CheckpointForTurn(ctx, turnID)
		if found {
			checkpoint = &row
		}
		return err
	})
	if err != nil {
		return "", nil, err
	}
	root, err := m.sessionCheckoutRoot(ctx, id)
	if err != nil {
		return "", nil, err
	}
	if checkpoint != nil && (checkpoint.FileState != checkpointFileReady || checkpoint.CheckoutRoot != root) {
		return "", nil, nil
	}
	files, err := deliveredFiles(ctx, root, result.Text, checkpoint)
	return root, files, err
}
