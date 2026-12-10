package speccycle

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	sdk "github.com/compozy/compozy/sdk/go"
	"github.com/compozy/compozy/sdk/go/contracts"
)

type testHost struct {
	annotation   *contracts.SessionAnnotationPayload
	agent        string
	failAnnotate bool
	annotations  int
}

func (h *testHost) Request(_ context.Context, method sdk.HostAPIMethod, params, result any) error {
	switch method {
	case sdk.HostAPIMethodSessionsStatus:
		status := result.(*contracts.SessionStatus)
		status.Agent = h.agent
		status.SessionID = params.(contracts.SessionTargetParams).SessionID
	case sdk.HostAPIMethodSessionsList:
		if h.annotation != nil {
			result.(*contracts.SessionsAnnotatedListResult).Sessions = []contracts.AnnotatedSessionSummary{{
				ID: h.annotation.Key, Annotation: *h.annotation,
			}}
		}
	case sdk.HostAPIMethodSessionsAnnotate:
		if h.failAnnotate {
			return errors.New("annotation unavailable")
		}
		h.annotation = params.(contracts.SessionsAnnotateParams).Annotation
		h.annotations++
	default:
		return errors.New("source unavailable")
	}
	return nil
}

func TestSpecCycleAttach(t *testing.T) {
	t.Parallel()
	t.Run("Should keep a durable attachment across a failed annotation and retry", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		workspace := sdk.ExtensionToolWorkspaceScope{ID: "ws-one", Root: dir}
		p := &provider{dataRoot: t.TempDir(), profile: "default"}
		host := &testHost{agent: "spec_conductor", failAnnotate: true}
		if _, err := p.attach(t.Context(), host, workspace, "sess-one", "invocation", dir); err == nil {
			t.Fatal("attach should reflect the failed annotation")
		}
		host.failAnnotate = false
		first, err := p.attach(t.Context(), host, workspace, "sess-one", "invocation", dir)
		if err != nil {
			t.Fatal(err)
		}
		again, err := p.attach(t.Context(), host, workspace, "sess-one", "invocation", dir)
		if err != nil || first != again || host.annotations != 1 || host.annotation.Kind != conductorRole {
			t.Fatalf("repeated attachment = %+v, annotation = %+v, error = %v", again, host.annotation, err)
		}
		reopened := &provider{dataRoot: p.dataRoot, profile: p.profile}
		binding, err := reopened.loadAttachment(workspace.ID, "sess-one")
		if err != nil || binding != first {
			t.Fatalf("reopened binding = %+v, error = %v", binding, err)
		}
		if _, err := reopened.loadAttachment("another-workspace", "sess-one"); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("another workspace resolved the attachment: %v", err)
		}
	})

	t.Run("Should reject paths that leave the workspace including directory symlinks", func(t *testing.T) {
		t.Parallel()
		root, outside := t.TempDir(), t.TempDir()
		link := filepath.Join(root, "linked")
		if err := os.Symlink(outside, link); err != nil {
			t.Skipf("directory symlinks unavailable: %v", err)
		}
		p := &provider{dataRoot: t.TempDir(), profile: "default"}
		host := &testHost{agent: "spec_conductor"}
		workspace := sdk.ExtensionToolWorkspaceScope{ID: "ws", Root: root}
		for _, path := range []string{"relative", outside, link} {
			if _, err := p.attach(t.Context(), host, workspace, "sess-one", "invocation", path); err == nil {
				t.Errorf("attach %q succeeded", path)
			}
		}
		if host.annotations != 0 {
			t.Fatalf("invalid attachment annotated session: %+v", host.annotation)
		}
	})

	t.Run("Should let children subscribe without activating a conductor panel", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		p := &provider{dataRoot: t.TempDir(), profile: "default"}
		host := &testHost{agent: "reviewer"}
		workspace := sdk.ExtensionToolWorkspaceScope{ID: "ws", Root: root}
		if _, err := p.attach(t.Context(), host, workspace, "sess-review", "invocation", root); err != nil {
			t.Fatal(err)
		}
		if host.annotation == nil || host.annotation.Kind != reviewerRole {
			t.Fatalf("child annotation = %+v", host.annotation)
		}
	})

	t.Run("Should keep a readable partial tree after source failures", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		if err := os.WriteFile(filepath.Join(root, "_slices.md"), []byte(twoPartPlan), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(
			filepath.Join(root, "_run.md"),
			[]byte("- Owner: sess-one\n- Reviewer: sess-r | findings absent.md | running"),
			0o600,
		); err != nil {
			t.Fatal(err)
		}
		p := &provider{}
		data := p.readSnapshot(
			t.Context(),
			&testHost{},
			attachment{Session: "sess-one", Workspace: "ws", Root: root, SpecDir: root},
		)
		tree, count := buildPanel(&data, "", 0)
		if len(tree.Tabs) != 6 || count != 0 || len(data.Partial) != 2 ||
			!strings.Contains(strings.Join(data.Partial, ","), "Reviewer findings") {
			t.Fatalf("partial sources = %v, tabs = %d, needs input = %d", data.Partial, len(tree.Tabs), count)
		}
	})
}
