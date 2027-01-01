package agentimport

import (
	"cmp"
	"context"
	"path/filepath"
	"slices"
	"strings"
)

const cronDir = "cron"

type hermes struct{ home, override string }

func (hermes) ID() string { return "hermes" }
func (h hermes) Detect(ctx context.Context) ([]Candidate, error) {
	root := cmp.Or(h.override, filepath.Join(h.home, ".hermes"))
	r, err := openReader(ctx, root)
	if err != nil {
		return nil, detectionError(err)
	}
	defer closeImportFile(r.root)
	var out []Candidate
	for _, file := range r.names("") {
		if slices.Contains(
			[]string{soulFile, agentsFile, "HERMES.md", ".hermes.md", "memories", cronDir, skillsDir},
			file,
		) {
			out = append(out, candidate(h.ID(), root, "", "default", "hermes"))
			break
		}
	}
	for _, id := range r.names("profiles") {
		folder := filepath.Join("profiles", id)
		if validID(id) && r.folder(folder) {
			out = append(out, candidate(h.ID(), root, folder, id, id))
		}
		if len(out) >= maxAgents {
			break
		}
	}
	return out, r.err
}

func (hermes) Read(ctx context.Context, c Candidate) (Bundle, error) {
	r, err := openReader(ctx, filepath.Join(c.root, c.folder))
	if err != nil {
		return Bundle{}, err
	}
	defer closeImportFile(r.root)
	b := Bundle{Source: c}
	b.markdown(r, "", soulFile, agentsFile, "HERMES.md", ".hermes.md")
	for _, name := range []string{"MEMORY.md", "USER.md"} {
		raw := r.text(filepath.Join("memories", name))
		for note := range strings.SplitSeq("\n"+raw+"\n", "\n§\n") {
			note = strings.TrimSpace(note)
			b.add(KindNote, name, note, fingerprint(name, note))
		}
	}
	bundled := map[string]bool{}
	for line := range strings.SplitSeq(r.text("skills/.bundled_manifest"), "\n") {
		name, _, ok := strings.Cut(line, ":")
		if ok {
			bundled[filepath.Base(strings.TrimSpace(name))] = true
		}
	}
	b.skills(r, skillsDir, 5, bundled)
	b.readJobs(r.text("cron/jobs.json"), nil)
	return r.finish(b)
}
