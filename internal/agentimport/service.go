package agentimport

import (
	"context"
	"crypto/rand"
	"encoding/json/v2"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/agentmemory"
	"github.com/compozy/compozy/internal/automation/model"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/fileutil"
)

type CreateJob func(context.Context, *model.Job) error

type Catalog interface{ Sync(context.Context) error }

type ticket struct {
	profile, name, digest string
	source                Source
	candidate             Candidate
	created               time.Time
}

type Service struct {
	mu       sync.Mutex
	exchange func(stage, destination string) error
	sources  []Source
	plans    map[string]ticket
	agents   string
	memory   *agentmemory.Store
}

func New(agents string, memory *agentmemory.Store) *Service {
	s := &Service{agents: agents, memory: memory, plans: make(map[string]ticket), exchange: exchange}
	if home, err := os.UserHomeDir(); err == nil {
		s.sources = defaults(home)
	}
	return s
}

func (s *Service) Sources(ctx context.Context) (Sources, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	host, err := os.Hostname()
	if err != nil {
		return Sources{}, ErrUnavailable
	}
	out := Sources{Computer: host, Sources: []Candidate{}, Unreadable: []string{}}
	for _, source := range s.sources {
		found, err := source.Detect(ctx)
		if err != nil {
			out.Unreadable = append(out.Unreadable, source.ID())
		}
		out.Sources = append(out.Sources, found...)
	}
	return out, nil
}

var nonSlug = regexp.MustCompile(`[^a-z0-9_-]+`)

func targetName(c Candidate) string {
	name := strings.Trim(nonSlug.ReplaceAllString(strings.ToLower(c.Name), "-"), "-_")
	if name == "" {
		return c.Product
	}
	if name[0] < 'a' || name[0] > 'z' {
		name = c.Product + "-" + name
	}
	name = name[:min(len(name), config.AgentNameMaxLength)]
	if config.ValidateAuthoredAgentName(name) != nil {
		return c.Product
	}
	return name
}

func (s *Service) Preview(ctx context.Context, profile string, req PlanRequest) (ImportPlan, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if req.SourceID == "" || profile == "" {
		return ImportPlan{}, ErrInvalid
	}
	missing := ErrExpired
	for _, source := range s.sources {
		found, err := source.Detect(ctx)
		if err != nil {
			missing = ErrUnavailable
		}
		for _, c := range found {
			if c.ID != req.SourceID {
				continue
			}
			name := req.Name
			if name == "" {
				name = targetName(c)
			}
			if config.ValidateAuthoredAgentName(name) != nil || strings.TrimSpace(name) != name {
				return ImportPlan{}, ErrInvalid
			}
			t := ticket{profile: profile, name: name, source: source, candidate: c, created: time.Now().UTC()}
			plan, _, err := s.project(ctx, &t)
			if err == nil {
				s.remember(t, &plan)
			}
			return plan, err
		}
	}
	return ImportPlan{}, missing
}

func (s *Service) remember(t ticket, p *ImportPlan) {
	for id, old := range s.plans {
		if time.Since(old.created) >= 30*time.Minute {
			delete(s.plans, id)
		}
	}
	if len(s.plans) >= 128 {
		var oldest string
		for id, old := range s.plans {
			if oldest == "" || old.created.Before(s.plans[oldest].created) {
				oldest = id
			}
		}
		delete(s.plans, oldest)
	}
	p.ID = rand.Text()
	t.digest = p.Digest
	s.plans[p.ID] = t
}

type origin struct {
	Product     string            `json:"product"`
	SourceID    string            `json:"source_id"`
	SourceAgent string            `json:"source_agent"`
	Profile     string            `json:"profile"`
	Date        time.Time         `json:"date"`
	Generation  string            `json:"generation"`
	Items       map[string]string `json:"items"`
}

func (t *ticket) memoryKey() agentmemory.Key {
	return agentmemory.Key{ProfileID: t.profile, Agent: t.name, Origin: "user"}
}

func (s *Service) target(t *ticket) (Target, error) {
	if s.memory == nil || s.agents == "" {
		return Target{}, ErrUnavailable
	}
	target := Target{Name: t.name, Date: t.created}
	path := filepath.Join(s.agents, t.name)
	dir, err := fileutil.OpenDirectory(path)
	if err == nil {
		defer closeImportFile(dir)
		raw, _, err := fileutil.ReadRegularFile(filepath.Join(path, receipt), 8<<20)
		var meta origin
		if err != nil || json.Unmarshal(raw, &meta) != nil || meta.SourceID != t.candidate.ID ||
			meta.Profile != t.profile ||
			meta.Items == nil {
			return Target{}, ErrConflict
		}
		target.Imported = meta.Items
		target.generation = meta.Generation
		if err := target.installed(dir); err != nil {
			return Target{}, err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return Target{}, ErrConflict
	}
	doc, err := s.memory.Read(t.memoryKey())
	if err != nil {
		return Target{}, ErrUnavailable
	}
	target.Memory = doc.Content
	if target.Imported == nil && target.Memory != "" {
		return Target{}, ErrConflict
	}
	return target, nil
}

func (s *Service) project(ctx context.Context, t *ticket) (ImportPlan, Target, error) {
	b, err := t.source.Read(ctx, t.candidate)
	if err != nil {
		return ImportPlan{}, Target{}, ErrInvalid
	}
	target, err := s.target(t)
	if err != nil {
		return ImportPlan{}, Target{}, err
	}
	plan := Plan(b, target)
	if plan.Digest == "" {
		return ImportPlan{}, Target{}, ErrInvalid
	}
	return plan, target, nil
}

func (s *Service) Apply(
	ctx context.Context,
	profile, id string,
	req ApplyRequest,
	jobs CreateJob,
	catalog Catalog,
) (Result, *ImportPlan, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.plans[id]
	if !ok || t.profile != profile || time.Since(t.created) >= 30*time.Minute {
		return Result{}, nil, ErrExpired
	}
	if req.Digest != t.digest || len(req.Selection) == 0 {
		return Result{}, nil, ErrInvalid
	}
	plan, target, err := s.project(ctx, &t)
	if err != nil {
		return Result{}, nil, err
	}
	if plan.Digest != t.digest {
		delete(s.plans, id)
		s.remember(t, &plan)
		return Result{}, &plan, ErrChanged
	}
	selected := make(map[string]bool)
	for _, id := range req.Selection {
		selected[id] = true
	}
	var items []PreviewItem
	for i := range plan.Items {
		item := &plan.Items[i]
		if selected[item.ID] && item.Selectable {
			items = append(items, *item)
		}
	}
	if len(items) != len(req.Selection) {
		return Result{}, nil, ErrInvalid
	}
	if err := s.publish(ctx, &t, &target, items); err != nil {
		return Result{}, nil, err
	}
	delete(s.plans, id)
	pending := catalog != nil && catalog.Sync(ctx) != nil
	if pending {
		jobs = nil
	}
	result := s.createJobs(ctx, &t, items, jobs)
	result.Created = target.Imported == nil
	result.CatalogPending = pending
	return result, nil, nil
}

func (target *Target) installed(dir *fileutil.Directory) error {
	names, err := dir.ReadDir()
	if err != nil {
		return ErrUnavailable
	}
	for _, name := range names {
		if strings.EqualFold(name, heartbeatFile) {
			target.Heartbeat = true
		}
	}
	skills, err := dir.OpenDirectory(skillsDir)
	if err == nil {
		defer closeImportFile(skills)
		installed, err := skills.ReadDir()
		if err != nil {
			return ErrUnavailable
		}
		target.Skills = map[string]bool{}
		for _, name := range installed {
			target.Skills[strings.ToLower(name)] = true
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return ErrConflict
	}
	return nil
}
