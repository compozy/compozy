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
	roots := []string{o.override}
	if o.override == "" {
		roots = nil
		home, err := openReader(ctx, o.home)
		if err != nil {
			return nil, nil
		}
		defer home.root.Close()
		for _, name := range home.names("") {
			if name == ".openclaw" || name == ".clawdbot" || name == ".moltbot" ||
				strings.HasPrefix(name, ".openclaw-") {
				roots = append(roots, filepath.Join(o.home, name))
			}
		}
	}
	var out []Candidate
	for _, root := range roots {
		r, err := openReader(ctx, root)
		if err != nil {
			continue
		}
		names := r.names("")
		ids := r.names("agents")
		for _, name := range names {
			if name == "workspace" {
				ids = append(ids, "main")
			} else if id, ok := strings.CutPrefix(name, "workspace-"); ok {
				ids = append(ids, id)
			}
		}
		if len(ids) == 0 && (r.folder("state") || r.folder("cron")) {
			ids = []string{"main"}
		}
		slices.Sort(ids)
		for _, id := range slices.Compact(ids) {
			if !validID(id) {
				continue
			}
			folder := "workspace-" + id
			if id == "main" && r.folder("workspace") {
				folder = "workspace"
			}
			if !r.folder(folder) && !r.folder(filepath.Join("agents", id)) && id != "main" {
				continue
			}
			name := id
			if id == "main" {
				name = strings.TrimPrefix(filepath.Base(root), ".")
			}
			out = append(out, candidate(o.ID(), root, folder, id, name))
			if len(out) == maxAgents {
				break
			}
		}
		r.root.Close()
		if len(out) == maxAgents {
			break
		}
	}
	return out, nil
}

func (openClaw) Read(ctx context.Context, c Candidate) (Bundle, error) {
	r, err := openReader(ctx, c.root)
	if err != nil {
		return Bundle{}, err
	}
	defer r.root.Close()
	b := Bundle{Source: c}
	b.markdown(r, c.folder, "SOUL.md", "AGENTS.md", "IDENTITY.md")
	for _, name := range []string{"USER.md", "MEMORY.md"} {
		b.notes(name, r.text(filepath.Join(c.folder, name)))
	}
	for _, name := range r.names(filepath.Join(c.folder, "memory")) {
		if validID(name) && strings.HasSuffix(name, ".md") && safeFolder(strings.TrimSuffix(name, ".md")) {
			b.notes(name, r.text(filepath.Join(c.folder, "memory", name)))
		}
	}
	b.skills(r, filepath.Join(c.folder, "skills"), 1, nil)
	seen := map[string]bool{}
	r.database("state/openclaw.sqlite", func(p *projection) { b.clawJobs(p, seen) })
	b.readJobs(r.text("cron/jobs.json"), seen)
	if !slices.ContainsFunc(b.entries, func(e entry) bool { return e.kind == "heartbeat" }) {
		b.add("heartbeat", "HEARTBEAT.md", r.text(filepath.Join(c.folder, "HEARTBEAT.md")), "heartbeat")
	}
	return r.finish(b)
}

func (b *Bundle) notes(name, body string) {
	when, _ := time.Parse(time.DateOnly, strings.TrimSuffix(name, ".md"))
	text, dropped := clean(body)
	if dropped > 0 {
		b.entries = append(
			b.entries,
			entry{kind: "note", title: name, key: fingerprint(name, "omitted"), omitted: dropped},
		)
	}
	for line := range strings.SplitSeq(text, "\n") {
		line = strings.TrimSpace(line)
		if line != "" {
			b.entries = append(
				b.entries,
				entry{kind: "note", title: name, body: line, key: fingerprint(name, line), date: when},
			)
		}
	}
}

func (b *Bundle) clawJobs(p *projection, seen map[string]bool) {
	scratch := map[string]string{}
	for _, row := range p.rows("cron_job_scratch", "store_key", "job_id", "content") {
		scratch[row["store_key"]+"\x00"+row["job_id"]] = row["content"]
	}
	for _, row := range p.rows("cron_jobs", "store_key", "job_id", "agent_id", "name", "job_json") {
		var j job
		if json.Unmarshal([]byte(row["job_json"]), &j) != nil {
			continue
		}
		j.ID = cmp.Or(row["job_id"], j.ID)
		seen[j.ID] = true
		if cmp.Or(row["agent_id"], j.Agent, "main") != b.Source.key {
			continue
		}
		j.Name = cmp.Or(j.Name, row["name"])
		b.routine(&j, false)
		key := row["store_key"] + "\x00" + j.ID
		b.add("heartbeat", "HEARTBEAT.md", scratch[key], key)
	}
}
