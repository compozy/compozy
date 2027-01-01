//go:build integration

package source

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"os"
	"path/filepath"
	"testing"
)

// IT-011
func TestFileTemplateReader(t *testing.T) {
	t.Parallel()
	t.Run("Should isolate template positions and detect a return to earlier bytes", func(t *testing.T) {
		t.Parallel()
		req := precheckRequest(t, "file", `{"path":"a.md"}`)
		write := func(name, content string) {
			t.Helper()
			if err := os.WriteFile(filepath.Join(req.Workspace.RootDir, name), []byte(content), 0600); err != nil {
				t.Fatal(err)
			}
		}
		read := func(owner, path string, position jsontext.Value, expected ...string) Result {
			t.Helper()
			req.SourceID, req.Params, req.State = owner, []byte(`{"path":"`+path+`"}`), position
			result, err := new(PrecheckReader).Read(t.Context(), req)
			if err != nil || len(result.Items) != len(expected) {
				t.Fatalf("%s read=%+v err=%v", owner, result, err)
			}
			for i, item := range result.Items {
				var attrs struct {
					Path   string `json:"path"`
					Change string `json:"change"`
				}
				if err := json.Unmarshal(
					item.Attributes,
					&attrs,
				); err != nil ||
					attrs.Path+":"+attrs.Change != expected[i] {
					t.Fatalf("item=%+v err=%v want=%q", item, err, expected[i])
				}
			}
			return result
		}
		first := read("first", "a.md", nil)
		second := read("second", "a.md", nil)
		third := read("third", "b.md", nil)
		write("a.md", "A")
		first = read("first", "a.md", first.State, "a.md:created")
		read("third", "b.md", third.State)
		read("first", "a.md", first.State)
		second = read("second", "a.md", second.State, "a.md:created")
		write("a.md", "B")
		first = read("first", "a.md", first.State, "a.md:modified")
		write("a.md", "A")
		first = read("first", "a.md", first.State, "a.md:modified")
		read("second", "a.md", second.State)
		read("first", "a.md", first.State)
		all := read("pattern", "*.md", nil, "a.md:created")
		write("a.md", "C")
		write("b.md", "D")
		batch := read("pattern", "*.md", all.State, "a.md:modified", "b.md:created")
		if batch.Items[0].Key == batch.Items[1].Key {
			t.Fatal("two paths share an item key")
		}
		saved, err := json.Marshal(batch)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(filepath.Join(req.Workspace.RootDir, "b.md")); err != nil {
			t.Fatal(err)
		}
		var resumed Result
		if err := json.Unmarshal(
			saved,
			&resumed,
		); err != nil || len(resumed.Items) != 2 ||
			resumed.Items[1].Title != "b.md" {
			t.Fatalf("pending batch=%+v err=%v", resumed, err)
		}
		read("pattern", "*.md", resumed.State, "b.md:deleted")
	})
}
