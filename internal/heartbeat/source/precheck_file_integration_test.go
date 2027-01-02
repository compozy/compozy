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
	t.Run("Should reject an oversized snapshot without returning a partial page", func(t *testing.T) {
		t.Parallel()
		req := precheckRequest(t, "file", `{"path":"*.csv"}`)
		req.Limits.MaxItems, req.Limits.MaxStateBytes = 1, 128
		for _, name := range []string{"a.csv", "b.csv", "c.csv"} {
			if err := os.WriteFile(filepath.Join(req.Workspace.RootDir, name), []byte("1"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		result, err := new(PrecheckReader).Read(t.Context(), req)
		requirePrecheckError(t, err, "source_state_too_large")
		if len(result.State) != 0 || len(result.Items) != 0 {
			t.Fatalf("partial snapshot: %+v", result)
		}
	})
	t.Run("Should resume each observed change before reading later edits", func(t *testing.T) {
		t.Parallel()
		req := precheckRequest(t, "file", `{"path":"*.csv"}`)
		req.Limits.MaxItems = 1
		write := func(name, content string) {
			t.Helper()
			if err := os.WriteFile(filepath.Join(req.Workspace.RootDir, name), []byte(content), 0600); err != nil {
				t.Fatal(err)
			}
		}
		remove := func(name string) {
			t.Helper()
			if err := os.Remove(filepath.Join(req.Workspace.RootDir, name)); err != nil {
				t.Fatal(err)
			}
		}
		read := func(want string, more bool) {
			t.Helper()
			result, err := new(PrecheckReader).Read(t.Context(), req)
			if err != nil || result.More != more || len(result.Items) > 1 {
				t.Fatalf("read=%+v err=%v want=%q more=%t", result, err, want, more)
			}
			var got string
			if len(result.Items) == 1 {
				got = result.Items[0].Title + ":" + result.Items[0].Summary
			}
			if got != want {
				t.Fatalf("change=%q want=%q", got, want)
			}
			req.State = result.State
		}
		read("", false)
		write("a.csv", "1")
		write("b.csv", "1")
		write("c.csv", "1")
		read("a.csv:created", true)
		remove("b.csv")
		write("c.csv", "2")
		read("b.csv:created", true)
		read("c.csv:created", false)
		read("b.csv:deleted", true)
		read("c.csv:modified", false)
		remove("a.csv")
		remove("c.csv")
		read("a.csv:deleted", true)
		write("c.csv", "2")
		read("c.csv:deleted", false)
		read("c.csv:created", false)
		read("", false)
	})
}
