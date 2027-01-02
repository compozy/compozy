package agentimport

import (
	"context"
	"crypto/rand"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"strings"

	"github.com/compozy/compozy/internal/agentmemory"
	"github.com/compozy/compozy/internal/automation/model"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/fileutil"
)

const receipt = "import.json"

func (s *Service) publish(ctx context.Context, t *ticket, target *Target, items []PreviewItem) error {
	home, err := fileutil.OpenDirectoryForMutation(filepath.Dir(s.agents))
	if err != nil {
		return ErrUnavailable
	}
	defer closeImportFile(home)
	agents, err := fileutil.OpenOrCreateDirectory(s.agents, 0700)
	if err != nil {
		return ErrUnavailable
	}
	defer closeImportFile(agents)
	// Stage outside the catalog. A watcher must never see a draft definition.
	temp, stage, err := home.CreateTemporaryDirectory(".agent-import-", 0700)
	if err != nil {
		return ErrUnavailable
	}
	var copied string
	defer func() {
		if errors.Is(err, errDisplacedTree) {
			slog.Error("The agent import kept a directory for recovery.", "recovery_directory", temp)
			return
		}
		if err := home.RemoveAll(temp); err != nil {
			slog.Warn("Could not remove an agent import staging directory.")
		}
	}()
	defer closeImportFile(stage)
	existing := target.Imported != nil
	if existing {
		old, err := agents.OpenDirectory(t.name)
		if err != nil {
			return ErrConflict
		}
		defer closeImportFile(old)
		if !matchesReceipt(old, target.generation) {
			return ErrConflict
		}
		if changesFiles(items) {
			if err := stage.CopyContentsFrom(old, ""); err != nil {
				return ErrConflict
			}
			copied, err = treeDigest(stage)
			if err != nil || !matchesReceipt(stage, target.generation) {
				return ErrConflict
			}
		}
	}
	meta := origin{Product: t.candidate.Product, SourceAgent: t.candidate.Name, SourceID: t.candidate.ID,
		Profile: t.profile, Date: t.created, Generation: rand.Text(), Items: map[string]string{}}
	maps.Copy(meta.Items, target.Imported)
	memory, err := stageItems(stage, &meta, target, items)
	if err != nil {
		return err
	}
	if err := writeReceipt(stage, &meta, copied != ""); err != nil {
		return ErrUnavailable
	}
	if err := stage.Sync(); err != nil {
		return ErrUnavailable
	}
	err = s.memory.PublishImport(t.memoryKey(), target.Memory, memory, meta.Generation, func() error {
		if ctx.Err() != nil {
			return ErrInvalid
		}
		return s.commitStage(home, agents, temp, t, target, &meta, copied)
	})
	return publicationError(err, temp)
}

func publicationError(err error, temp string) error {
	if errors.Is(err, errDisplacedTree) {
		return fmt.Errorf("%w: recover local changes from %s", ErrConflict, temp)
	}
	if errors.Is(err, agentmemory.ErrConflict) || errors.Is(err, ErrConflict) {
		return ErrConflict
	}
	if err != nil {
		return ErrUnavailable
	}
	return nil
}

func (s *Service) commitStage(
	home, agents *fileutil.Directory, temp string, t *ticket, target *Target, meta *origin, copied string,
) error {
	if target.Imported != nil {
		current, err := agents.OpenDirectoryForMutation(t.name)
		if err != nil {
			return ErrConflict
		}
		defer closeImportFile(current)
		if !matchesReceipt(current, target.generation) {
			return ErrConflict
		}
		if copied == "" {
			return writeReceipt(current, meta, true)
		}
		return s.replaceAgent(home, temp, t.name, copied)
	}
	bound, err := home.OpenDirectoryForMove(temp)
	if err != nil {
		return ErrUnavailable
	}
	defer closeImportFile(bound)
	moved, err := bound.MoveTo(agents, t.name, false)
	if moved.Committed() {
		return nil
	}
	if moved.Collision() {
		return ErrConflict
	}
	return err
}

func changesFiles(items []PreviewItem) bool {
	for i := range items {
		if items[i].Kind != KindNote && items[i].Kind != KindRoutine {
			return true
		}
	}
	return false
}

func matchesReceipt(dir *fileutil.Directory, generation string) bool {
	data, _, err := dir.ReadRegularFile(receipt)
	var meta origin
	return err == nil && generation != "" && json.Unmarshal(data, &meta) == nil && meta.Generation == generation
}

func stageItems(stage *fileutil.Directory, meta *origin, target *Target, items []PreviewItem) (string, error) {
	var body, heartbeat []string
	memory := target.Memory
	for i := range items {
		item := &items[i]
		switch item.Kind {
		case KindInstructions:
			body = append(body, item.Text)
		case KindHeartbeat:
			heartbeat = append(heartbeat, item.Text)
		case KindSkill:
			if err := stageSkill(stage, item); err != nil {
				return "", ErrConflict
			}
		case KindNote:
			next, ok := appendNote(memory, item.Text)
			if !ok {
				return "", ErrInvalid
			}
			memory = next
		case KindRoutine:
			continue
		default:
			return "", ErrInvalid
		}
		meta.Items[item.ID] = fingerprint(item.Text)
	}
	if target.Imported == nil || changesFiles(items) {
		if err := definition(stage, target, body); err != nil {
			return "", ErrInvalid
		}
	}
	if len(heartbeat) > 0 {
		text := strings.Join(heartbeat, "\n\n")
		if len(text) > 32768 {
			return "", ErrInvalid
		}
		raw := []byte("---\nversion: 1\nenabled: false\n---\n" + text + "\n")
		if err := stage.AtomicWriteFile(heartbeatFile, raw, 0600, false); err != nil {
			return "", ErrConflict
		}
	}
	return memory, nil
}

func definition(stage *fileutil.Directory, target *Target, body []string) error {
	const file = config.AgentDefinitionFileName
	prompt := strings.Join(body, "\n\n")
	if target.Imported != nil {
		data, _, err := stage.ReadRegularFile(file)
		if err != nil {
			return err
		}
		if prompt == "" {
			return nil
		}
		data = append(data, []byte("\n\n"+prompt+"\n")...)
		if _, err := config.ParseAgentDef(data); err != nil {
			return err
		}
		return stage.AtomicWriteFile(file, data, 0600, true)
	}
	if prompt == "" {
		prompt = target.Name
	}
	draft := config.AgentDefinitionDraft{Name: target.Name, Prompt: prompt, Kind: config.AgentKindAlwaysOn}
	draft.Permissions = string(config.NewAgentPermissions(draft.Kind, "", ""))
	data, _, err := config.RenderAgentDefinition(draft)
	if err != nil {
		return err
	}
	return stage.AtomicWriteFile(file, data, 0600, false)
}

func stageSkill(stage *fileutil.Directory, item *PreviewItem) error {
	if !validID(item.Title) {
		return ErrInvalid
	}
	dir, err := stage.OpenDirectoryForMutation(skillsDir)
	if errors.Is(err, os.ErrNotExist) {
		dir, err = stage.CreateDirectory(skillsDir, 0700)
	}
	if err != nil {
		return err
	}
	defer closeImportFile(dir)
	skill, err := dir.CreateDirectory(item.Title, 0700)
	if err != nil {
		return err
	}
	defer closeImportFile(skill)
	return skill.AtomicWriteFile(skillFile, []byte(item.Text+"\n"), 0600, false)
}

func writeReceipt(dir *fileutil.Directory, meta *origin, replace bool) error {
	data, err := json.Marshal(meta, json.Deterministic(true))
	if err != nil {
		return err
	}
	return dir.AtomicWriteFile(receipt, data, 0600, replace)
}

func (s *Service) createJobs(ctx context.Context, t *ticket, items []PreviewItem, jobs CreateJob) Result {
	result := Result{Agent: t.name, SourceMayStillRun: true, FailedRoutines: []string{}}
	for i := range items {
		item := &items[i]
		if item.Kind != KindRoutine {
			continue
		}
		if jobs == nil {
			result.FailedRoutines = append(result.FailedRoutines, item.Title)
			continue
		}
		job := model.Job{
			ID:   "job-" + fingerprint(t.profile, t.name, t.candidate.ID, item.ID)[:16],
			Name: item.Title, AgentName: t.name, ProfileID: t.profile, Scope: model.AutomationScopeGlobal,
			TargetKind: model.TargetKindAgent, Prompt: item.Text, Schedule: item.Schedule,
			Source: model.JobSourceDynamic, Enabled: false, Retry: model.DefaultRetryConfig(),
			FireLimit: model.DefaultFireLimitConfig(), FailureLimit: model.DefaultFailureLimit(),
		}
		if err := jobs(ctx, &job); err != nil {
			result.FailedRoutines = append(result.FailedRoutines, item.Title)
			continue
		}
		result.PausedRoutines++
		if err := s.recordJob(t, item); err != nil {
			result.ProvenancePending = true
		}
	}
	return result
}

func (s *Service) recordJob(t *ticket, item *PreviewItem) error {
	dir, err := fileutil.OpenDirectoryForMutation(filepath.Join(s.agents, t.name))
	if err != nil {
		return ErrUnavailable
	}
	defer closeImportFile(dir)
	data, _, err := dir.ReadRegularFile(receipt)
	var meta origin
	if err != nil || json.Unmarshal(data, &meta) != nil || meta.SourceID != t.candidate.ID || meta.Items == nil {
		return ErrUnavailable
	}
	meta.Items[item.ID] = fingerprint(item.Text)
	return writeReceipt(dir, &meta, true)
}
