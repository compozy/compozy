package agentimport

import (
	"context"
	"crypto/rand"
	"encoding/json/v2"
	"errors"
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

func (s *Service) publish(ctx context.Context, t *ticket, target *Target, items []AgentImportItem) error {
	home, err := fileutil.OpenDirectoryForMutation(filepath.Dir(s.agents))
	if err != nil {
		return ErrUnavailable
	}
	defer home.Close()
	agents, err := fileutil.OpenOrCreateDirectory(s.agents, 0700)
	if err != nil {
		return ErrUnavailable
	}
	defer agents.Close()
	// Stage outside the catalog. A watcher must never see a draft definition.
	temp, stage, err := home.CreateTemporaryDirectory(".agent-import-", 0700)
	if err != nil {
		return ErrUnavailable
	}
	defer home.RemoveAll(temp)
	defer stage.Close()
	existing := target.Imported != nil
	if existing {
		old, err := agents.OpenDirectory(t.name)
		if err != nil {
			return ErrConflict
		}
		defer old.Close()
		if !matchesReceipt(old, target.generation) {
			return ErrConflict
		}
		if changesFiles(items) {
			if err := stage.CopyContentsFrom(old, receipt); err != nil {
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
	if err := writeReceipt(stage, &meta, false); err != nil {
		return ErrUnavailable
	}
	if err := stage.Sync(); err != nil {
		return ErrUnavailable
	}
	err = s.memory.PublishImport(t.memoryKey(), target.Memory, memory, meta.Generation, func() error {
		if ctx.Err() != nil {
			return ErrInvalid
		}
		if existing {
			current, err := agents.OpenDirectoryForMutation(t.name)
			if err != nil {
				return ErrConflict
			}
			defer current.Close()
			if !matchesReceipt(current, target.generation) {
				return ErrConflict
			}
			if !changesFiles(items) {
				return writeReceipt(current, &meta, true)
			}
			return exchange(filepath.Join(filepath.Dir(s.agents), temp), filepath.Join(s.agents, t.name))
		}
		bound, err := home.OpenDirectoryForMove(temp)
		if err != nil {
			return ErrUnavailable
		}
		defer bound.Close()
		moved, err := bound.MoveTo(agents, t.name, false)
		if moved.Committed() {
			return nil
		}
		if moved.Collision() {
			return ErrConflict
		}
		return err
	})
	if errors.Is(err, agentmemory.ErrConflict) || errors.Is(err, ErrConflict) {
		return ErrConflict
	}
	if err != nil {
		return ErrUnavailable
	}
	return nil
}

func changesFiles(items []AgentImportItem) bool {
	for i := range items {
		if items[i].Kind != "note" && items[i].Kind != "routine" {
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

func stageItems(stage *fileutil.Directory, meta *origin, target *Target, items []AgentImportItem) (string, error) {
	var body, heartbeat []string
	memory := target.Memory
	for i := range items {
		item := &items[i]
		switch item.Kind {
		case "instructions":
			body = append(body, item.Text)
		case "heartbeat":
			heartbeat = append(heartbeat, item.Text)
		case "skill":
			if err := stageSkill(stage, item); err != nil {
				return "", ErrConflict
			}
		case "note":
			next, ok := appendNote(memory, item.Text)
			if !ok {
				return "", ErrInvalid
			}
			memory = next
		case "routine":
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
		if err := stage.AtomicWriteFile("HEARTBEAT.md", raw, 0600, false); err != nil {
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

func stageSkill(stage *fileutil.Directory, item *AgentImportItem) error {
	if !validID(item.Title) {
		return ErrInvalid
	}
	dir, err := stage.OpenDirectoryForMutation("skills")
	if errors.Is(err, os.ErrNotExist) {
		dir, err = stage.CreateDirectory("skills", 0700)
	}
	if err != nil {
		return err
	}
	defer dir.Close()
	skill, err := dir.CreateDirectory(item.Title, 0700)
	if err != nil {
		return err
	}
	defer skill.Close()
	return skill.AtomicWriteFile("SKILL.md", []byte(item.Text+"\n"), 0600, false)
}

func writeReceipt(dir *fileutil.Directory, meta *origin, replace bool) error {
	data, err := json.Marshal(meta, json.Deterministic(true))
	if err != nil {
		return err
	}
	return dir.AtomicWriteFile(receipt, data, 0600, replace)
}

func (s *Service) createJobs(ctx context.Context, t *ticket, items []AgentImportItem, jobs Jobs) Result {
	result := Result{Agent: t.name, SourceMayStillRun: true, FailedRoutines: []string{}}
	for i := range items {
		item := &items[i]
		if item.Kind != "routine" {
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
		if _, err := jobs.CreateJob(ctx, job); err != nil {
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

func (s *Service) recordJob(t *ticket, item *AgentImportItem) error {
	dir, err := fileutil.OpenDirectoryForMutation(filepath.Join(s.agents, t.name))
	if err != nil {
		return ErrUnavailable
	}
	defer dir.Close()
	data, _, err := dir.ReadRegularFile(receipt)
	var meta origin
	if err != nil || json.Unmarshal(data, &meta) != nil || meta.SourceID != t.candidate.ID || meta.Items == nil {
		return ErrUnavailable
	}
	meta.Items[item.ID] = fingerprint(item.Text)
	return writeReceipt(dir, &meta, true)
}
