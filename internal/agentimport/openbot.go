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
		filepath.Join(o.home, "Library", "Application Support", openBotDir),
		filepath.Join(o.home, ".config", openBotDir),
	}
	if o.appdata != "" {
		dirs = append(dirs, filepath.Join(o.appdata, openBotDir))
	}
	var failure error
	var out []Candidate
	for _, dir := range dirs {
		r, err := openReader(ctx, dir)
		if err != nil {
			if detectionError(err) != nil {
				failure = ErrUnavailable
			}
			continue
		}
		r.database(openBotDatabase, func(p *projection) {
			for _, row := range p.rows("projection_agents", agentColumn, "agent_json") {
				id := row[agentColumn]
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
				c.workspace = filepath.Join(o.home, openBotDir)
				out = append(out, c)
			}
		})
		closeImportFile(r.root)
		if r.err != nil {
			failure = ErrUnavailable
		}
		if len(out) > 0 {
			break
		}
	}
	return out, failure
}

func (openBot) Read(ctx context.Context, c Candidate) (Bundle, error) {
	r, err := openReader(ctx, c.root)
	if err != nil {
		return Bundle{}, err
	}
	defer closeImportFile(r.root)
	b := Bundle{Source: c}
	r.database(openBotDatabase, func(p *projection) {
		agents := p.rows("projection_agents", agentColumn)
		if !slices.ContainsFunc(agents, func(row map[string]string) bool { return row[agentColumn] == c.key }) {
			p.err = ErrInvalid
			return
		}
		notes := p.rows("projection_agent_memories", agentColumn, "memory_id", textColumn, "created_at", "archived_at")
		for _, row := range notes {
			if row[agentColumn] != c.key || row["archived_at"] != "" || row[textColumn] == "" {
				continue
			}
			when := noteDate(time.RFC3339, row["created_at"])
			b.entries = append(
				b.entries,
				entry{
					kind:  KindNote,
					key:   cmp.Or(row["memory_id"], row[textColumn]),
					title: openBotDir,
					body:  row[textColumn],
					date:  when,
				},
			)
		}
		b.botRoutines(p)
	})
	if folders, err := openReader(ctx, c.workspace); err == nil {
		defer closeImportFile(folders.root)
		folders.sum, folders.remaining, folders.files = r.sum, r.remaining, r.files
		for _, prefix := range []string{"Agents", "Bots"} {
			path := filepath.Join(prefix, c.key)
			if !folders.folder(path) {
				continue
			}
			for _, name := range []string{agentsFile, "CLAUDE.md"} {
				if body := folders.text(filepath.Join(path, name)); body != "" {
					b.add(KindInstructions, name, body, name)
					break
				}
			}
			for _, dir := range []string{".agents", ".claude"} {
				b.skills(folders, filepath.Join(path, dir, skillsDir), 1, nil)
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
	for _, row := range p.rows("projection_routine_triggers", routineColumn, "schedule_json") {
		triggers[row[routineColumn]] = row["schedule_json"]
	}
	rows := p.rows("projection_agent_routines", agentColumn, routineColumn, nameColumn, "instruction",
		"timezone", "check_script", "ends_at")
	for _, row := range rows {
		if row[agentColumn] != b.Source.key || row[routineColumn] == "" {
			continue
		}
		j := job{
			ID:       row[routineColumn],
			Name:     row[nameColumn],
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
