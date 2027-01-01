package agentimport

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"path/filepath"
	"slices"
	"time"
)

type openBot struct{ home, appdata string }

func (openBot) ID() string { return "openbot" }

func (o openBot) Detect(ctx context.Context) ([]Candidate, error) {
	dirs := []string{
		filepath.Join(o.home, "Library", "Application Support", "OpenBot"),
		filepath.Join(o.home, ".config", "OpenBot"),
	}
	if o.appdata != "" {
		dirs = append(dirs, filepath.Join(o.appdata, "OpenBot"))
	}
	var out []Candidate
	for _, dir := range dirs {
		r, err := openReader(ctx, dir)
		if err != nil {
			continue
		}
		r.database("openbot.db", func(p *projection) {
			for _, row := range p.rows("projection_agents", "agent_id", "agent_json") {
				id := row["agent_id"]
				if !validID(id) || len(out) >= maxAgents {
					continue
				}
				var info struct {
					Name  string `json:"name"`
					Title string `json:"title"`
				}
				if err := json.Unmarshal([]byte(row["agent_json"]), &info); err != nil {
					info.Name = id
				}
				c := candidate(o.ID(), dir, "", id, cmp.Or(info.Name, info.Title, id))
				c.workspace = filepath.Join(o.home, "OpenBot")
				out = append(out, c)
			}
		})
		r.root.Close()
		if len(out) > 0 {
			return out, r.err
		}
	}
	return out, nil
}

func (openBot) Read(ctx context.Context, c Candidate) (Bundle, error) {
	r, err := openReader(ctx, c.root)
	if err != nil {
		return Bundle{}, err
	}
	defer r.root.Close()
	b := Bundle{Source: c}
	r.database("openbot.db", func(p *projection) {
		agents := p.rows("projection_agents", "agent_id")
		if !slices.ContainsFunc(agents, func(row map[string]string) bool { return row["agent_id"] == c.key }) {
			p.err = ErrInvalid
			return
		}
		notes := p.rows("projection_agent_memories", "agent_id", "memory_id", "text", "created_at", "archived_at")
		for _, row := range notes {
			if row["agent_id"] != c.key || row["archived_at"] != "" || row["text"] == "" {
				continue
			}
			when, _ := time.Parse(time.RFC3339, row["created_at"])
			b.entries = append(
				b.entries,
				entry{
					kind:  "note",
					key:   cmp.Or(row["memory_id"], row["text"]),
					title: "OpenBot",
					body:  row["text"],
					date:  when,
				},
			)
		}
		b.botRoutines(p)
	})
	if folders, err := openReader(ctx, c.workspace); err == nil {
		defer folders.root.Close()
		folders.sum, folders.remaining, folders.files = r.sum, r.remaining, r.files
		for _, prefix := range []string{"Agents", "Bots"} {
			path := filepath.Join(prefix, c.key)
			if !folders.folder(path) {
				continue
			}
			for _, name := range []string{"AGENTS.md", "CLAUDE.md"} {
				if body := folders.text(filepath.Join(path, name)); body != "" {
					b.add("instructions", name, body, name)
					break
				}
			}
			for _, dir := range []string{".agents", ".claude"} {
				b.skills(folders, filepath.Join(path, dir, "skills"), 1, nil)
			}
			break
		}
		if folders.err != nil {
			return Bundle{}, folders.err
		}
	}
	return r.finish(b)
}

func (b *Bundle) botRoutines(p *projection) {
	triggers := map[string]string{}
	for _, row := range p.rows("projection_routine_triggers", "routine_id", "schedule_json") {
		triggers[row["routine_id"]] = row["schedule_json"]
	}
	rows := p.rows("projection_agent_routines", "agent_id", "routine_id", "name", "instruction",
		"timezone", "check_script", "ends_at")
	for _, row := range rows {
		if row["agent_id"] != b.Source.key || row["routine_id"] == "" {
			continue
		}
		j := job{
			ID:       row["routine_id"],
			Name:     row["name"],
			Prompt:   row["instruction"],
			Timezone: row["timezone"],
			Script:   row["check_script"],
		}
		if err := json.Unmarshal([]byte(triggers[j.ID]), &j.Schedule); err != nil {
			j.Schedule = schedule{}
		}
		b.routine(&j, row["ends_at"] != "")
	}
}
