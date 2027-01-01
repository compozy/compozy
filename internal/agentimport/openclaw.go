package agentimport

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

type openClaw struct{ home, override string }

func (openClaw) ID() string { return "openclaw" }

func (o openClaw) Detect(ctx context.Context) ([]Candidate, error) {
	roots, err := o.roots(ctx)
	if err != nil {
		return nil, err
	}
	var failure error
	var out []Candidate
	for _, root := range roots {
		r, err := openReader(ctx, root)
		if err != nil {
			if detectionError(err) != nil {
				failure = ErrUnavailable
			}
			continue
		}
		r.database(openClawDatabase, func(p *projection) {
			p.selectColumns("cron_jobs", []string{agentColumn})
		})
		found := o.candidates(r, root, maxAgents-len(out))
		closeImportFile(r.root)
		if r.err != nil {
			failure = ErrUnavailable
			continue
		}
		out = append(out, found...)
		if len(out) == maxAgents {
			break
		}
	}
	return out, failure
}

func (openClaw) Read(ctx context.Context, c Candidate) (Bundle, error) {
	r, err := openReader(ctx, c.root)
	if err != nil {
		return Bundle{}, err
	}
	defer closeImportFile(r.root)
	b := Bundle{Source: c}
	b.markdown(r, c.folder, soulFile, agentsFile, "IDENTITY.md")
	for _, name := range []string{"USER.md", "MEMORY.md"} {
		b.notes(name, r.text(filepath.Join(c.folder, name)))
	}
	for _, name := range r.names(filepath.Join(c.folder, "memory")) {
		if validID(name) && strings.HasSuffix(name, markdownSuffix) &&
			safeFolder(strings.TrimSuffix(name, markdownSuffix)) {
			b.notes(name, r.text(filepath.Join(c.folder, "memory", name)))
		}
	}
	b.skills(r, filepath.Join(c.folder, skillsDir), 1, nil)
	seen := map[string]bool{}
	r.database(openClawDatabase, func(p *projection) { b.clawJobs(p, seen) })
	b.readJobs(r.text("cron/jobs.json"), seen)
	if !slices.ContainsFunc(b.entries, func(e entry) bool { return e.kind == KindHeartbeat }) {
		b.add(KindHeartbeat, heartbeatFile, r.text(filepath.Join(c.folder, heartbeatFile)), KindHeartbeat)
	}
	return r.finish(b)
}

func (b *Bundle) notes(name, body string) {
	when := noteDate(time.DateOnly, strings.TrimSuffix(name, markdownSuffix))
	text, dropped := clean(body)
	if dropped > 0 {
		b.entries = append(
			b.entries,
			entry{kind: KindNote, title: name, key: fingerprint(name, "omitted"), omitted: dropped},
		)
	}
	for line := range strings.SplitSeq(text, "\n") {
		line = strings.TrimSpace(line)
		if line != "" {
			b.entries = append(
				b.entries,
				entry{kind: KindNote, title: name, body: line, key: fingerprint(name, line), date: when},
			)
		}
	}
}

func (b *Bundle) clawJobs(p *projection, seen map[string]bool) {
	scratch := map[string]string{}
	for _, row := range p.rows("cron_job_scratch", storeColumn, jobColumn, "content") {
		scratch[row[storeColumn]+"\x00"+row[jobColumn]] = row["content"]
	}
	for _, row := range p.rows("cron_jobs", storeColumn, jobColumn, agentColumn, nameColumn, "job_json") {
		var j job
		if json.Unmarshal([]byte(row["job_json"]), &j) != nil {
			continue
		}
		j.ID = cmp.Or(row[jobColumn], j.ID)
		seen[j.ID] = true
		if cmp.Or(row[agentColumn], j.Agent, mainAgent) != b.Source.key {
			continue
		}
		j.Name = cmp.Or(j.Name, row[nameColumn])
		b.routine(&j, false)
		key := row[storeColumn] + "\x00" + j.ID
		b.add(KindHeartbeat, heartbeatFile, scratch[key], key)
	}
}

func (o openClaw) candidates(r *reader, root string, limit int) []Candidate {
	var out []Candidate
	names := r.names("")
	ids := r.names("agents")
	for _, name := range names {
		if name == defaultWorkspace {
			ids = append(ids, mainAgent)
		} else if id, ok := strings.CutPrefix(name, "workspace-"); ok {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 && (r.folder("state") || r.folder(cronDir)) {
		ids = []string{mainAgent}
	}
	slices.Sort(ids)
	for _, id := range slices.Compact(ids) {
		if !validID(id) {
			continue
		}
		folder := "workspace-" + id
		if id == mainAgent && r.folder(defaultWorkspace) {
			folder = defaultWorkspace
		}
		if !r.folder(folder) && !r.folder(filepath.Join("agents", id)) && id != mainAgent {
			continue
		}
		name := id
		if id == mainAgent {
			name = strings.TrimPrefix(filepath.Base(root), ".")
		}
		out = append(out, candidate(o.ID(), root, folder, id, name))
		if len(out) == limit {
			break
		}
	}
	return out
}

func (o openClaw) roots(ctx context.Context) ([]string, error) {
	roots := []string{o.override}
	if o.override == "" {
		roots = nil
		home, err := openReader(ctx, o.home)
		if err != nil {
			return nil, detectionError(err)
		}
		defer closeImportFile(home.root)
		for _, name := range home.names("") {
			if name == ".openclaw" || name == ".clawdbot" || name == ".moltbot" ||
				strings.HasPrefix(name, ".openclaw-") {
				roots = append(roots, filepath.Join(o.home, name))
			}
		}
		return roots, home.err
	}
	return roots, nil
}
