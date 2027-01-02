package agentimport

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/agentmemory"
	"github.com/compozy/compozy/internal/config"
)

const canExchange = runtime.GOOS == "linux" || runtime.GOOS == "darwin"

// IT-030. Only the live receipt commits the notes after an interrupted publication.
func testImportPublication(t *testing.T) {
	t.Helper()
	for _, scenario := range []string{"no edit", "edit", "second edit", "comparison failure", "rollback failure"} {
		t.Run("Should preserve local work during a second publication with "+scenario, func(t *testing.T) {
			t.Parallel()
			root := tempHome(t)
			fixture(t, root, agentsFile, "Review changes.")
			s, first := previewSource(t, hermes{override: root})
			if _, _, err := s.Apply(t.Context(), "profile", first.ID, selection(&first), nil, nil); err != nil {
				t.Fatal(err)
			}
			fixture(t, root, soulFile, "List the results.")
			fixture(t, root, "memories/MEMORY.md", "Monday")
			next, err := s.Preview(t.Context(), "profile", PlanRequest{SourceID: first.Source.ID})
			if err != nil {
				t.Fatal(err)
			}
			live := filepath.Join(s.agents, first.Agent)
			var displaced string
			s.exchange = func(stage, destination string) error {
				if displaced == "" {
					displaced = stage
					if scenario != "no edit" {
						fixture(t, destination, config.AgentDefinitionFileName, "Local edit.")
					}
				} else if err := beforeRollback(t, scenario, destination); err != nil {
					return err
				}
				return exchange(stage, destination)
			}
			_, _, err = s.Apply(t.Context(), "profile", next.ID, selection(&next), nil, nil)
			assertPublication(t, scenario, live, displaced, err)
			published := canExchange && (scenario == "no edit" || scenario == "rollback failure")
			assertImportMemory(t, s, &first, published)
		})
	}
	t.Run(
		"Should preserve an unrelated agent and roll back pending memory on a publication failure",
		func(t *testing.T) {
			t.Parallel()
			dir := tempHome(t)
			fixture(t, dir, "AGENTS.md", "Review changes.")
			fixture(t, dir, "memories/MEMORY.md", "Monday")
			s, p := previewSource(t, hermes{override: dir})
			target, err := s.target(new(s.plans[p.ID]))
			if err != nil {
				t.Fatal(err)
			}
			path := fixture(t, s.agents, p.Agent+"/AGENT.md", "Local edit.")
			if _, _, err := s.Apply(
				t.Context(),
				"profile",
				p.ID,
				selection(&p),
				nil,
				nil,
			); !errors.Is(
				err,
				ErrConflict,
			) {
				t.Fatal(err)
			}
			if err := s.publish(t.Context(), new(s.plans[p.ID]), &target, p.Items[:2]); err == nil {
				t.Fatal("colliding publication succeeded")
			}
			if data, err := os.ReadFile(path); err != nil || string(data) != "Local edit." {
				t.Fatal("existing definition changed")
			}
			doc, err := s.memory.Read(agentmemory.Key{Agent: p.Agent, ProfileID: "profile", Origin: "user"})
			if err != nil || doc.Content != "" {
				t.Fatal("memory escaped failed publication")
			}
		},
	)
}

func beforeRollback(t *testing.T, scenario, destination string) error {
	t.Helper()
	switch scenario {
	case "rollback failure":
		return os.ErrPermission
	case "second edit", "comparison failure":
		fixture(t, destination, "notes.md", "Second edit.")
		if scenario == "comparison failure" {
			if err := os.Symlink("notes.md", filepath.Join(destination, "alias")); err != nil {
				t.Fatal(err)
			}
		}
	}
	return nil
}

func assertPublication(t *testing.T, scenario, live, displaced string, err error) {
	t.Helper()

	if displaced == "" {
		t.Fatal("the second import did not reach publication")
	}
	if scenario == "no edit" && canExchange {
		if err != nil {
			t.Fatal(err)
		}
	} else if !errors.Is(err, ErrConflict) {
		t.Fatalf("expected a conflict, got %v", err)
	}
	secondEdit := scenario == "second edit" || scenario == "comparison failure"
	if canExchange && (scenario == "rollback failure" || secondEdit) {
		if !strings.Contains(err.Error(), filepath.Base(displaced)) {
			t.Fatalf("missing recovery directory in %v", err)
		}
		if secondEdit {
			data, err := os.ReadFile(filepath.Join(displaced, "notes.md"))
			if err != nil || string(data) != "Second edit." {
				t.Fatalf("lost the second edit during rollback: %v", err)
			}
		} else {
			live = displaced
		}
	} else if _, err := os.Stat(displaced); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unexpected staging directory: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(live, config.AgentDefinitionFileName))
	if err != nil {
		t.Fatal(err)
	}
	if scenario != "no edit" && string(data) != "Local edit." {
		t.Fatal("publication lost the local edit")
	}
	if scenario == "no edit" && strings.Contains(string(data), "List the results.") != canExchange {
		t.Fatal("unexpected change to the live definition")
	}
}

func assertImportMemory(t *testing.T, s *Service, first *ImportPlan, published bool) {
	t.Helper()
	store := agentmemory.NewStore(filepath.Dir(s.agents))
	key := agentmemory.Key{Agent: first.Agent, ProfileID: "profile", Origin: "user"}
	doc, err := store.Read(key)
	if err != nil {
		t.Fatal(err)
	}
	if published && strings.Count(doc.Content, "Monday") != 1 || !published && doc.Content != "" {
		t.Fatalf("published = %t, recovered memory = %q", published, doc.Content)
	}
	again, err := s.Preview(t.Context(), "profile", PlanRequest{SourceID: first.Source.ID})
	if err != nil {
		t.Fatal(err)
	}
	offered := slices.ContainsFunc(again.Items, func(item PreviewItem) bool { return item.Kind == KindNote })
	if offered == published {
		t.Fatalf("published = %t, preview offered the note = %t", published, offered)
	}
}
