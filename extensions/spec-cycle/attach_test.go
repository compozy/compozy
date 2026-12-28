package speccycle

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/store"
	sdk "github.com/compozy/compozy/sdk/go"
	"github.com/compozy/compozy/sdk/go/contracts"
)

var errAnnotationUnavailable = errors.New("annotation unavailable")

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
			return errAnnotationUnavailable
		}
		payload := params.(contracts.SessionsAnnotateParams).Annotation
		annotation := store.SessionAnnotation(*payload)
		if err := annotation.Validate(); err != nil {
			return err
		}
		h.annotation = payload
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
		if _, err := p.attach(t.Context(), host, workspace, "sess-one", "invocation", dir); !errors.Is(
			err, errAnnotationUnavailable,
		) || !strings.Contains(err.Error(), "annotate attached session") {
			t.Fatalf("attachment error = %v, want wrapped annotation failure", err)
		}
		if _, err := p.loadAttachment(t.Context(), workspace.ID, "sess-one"); err != nil {
			t.Fatalf("first attachment was not persisted: %v", err)
		}
		host.failAnnotate = false
		first, err := p.attach(t.Context(), host, workspace, "sess-one", "invocation", dir)
		if err != nil {
			t.Fatal(err)
		}
		again, err := p.attach(t.Context(), host, workspace, "sess-one", "invocation", dir)
		if err != nil || first != again || host.annotations != 1 || host.annotation.Kind != leadKind {
			t.Fatalf("repeated attachment = %+v, annotation = %+v, error = %v", again, host.annotation, err)
		}
		reopened := &provider{dataRoot: p.dataRoot, profile: p.profile}
		binding, err := reopened.loadAttachment(t.Context(), workspace.ID, "sess-one")
		if err != nil || binding != first {
			t.Fatalf("reopened binding = %+v, error = %v", binding, err)
		}
		if _, err := reopened.loadAttachment(
			t.Context(),
			"another-workspace",
			"sess-one",
		); !errors.Is(
			err,
			os.ErrNotExist,
		) {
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

	t.Run("Should replace the persisted directory for each role", func(t *testing.T) {
		t.Parallel()
		for _, role := range []string{"spec_conductor", "code_implementer", "reviewer"} {
			root := t.TempDir()
			next := filepath.Join(root, "next")
			if err := os.Mkdir(next, 0o700); err != nil {
				t.Fatal(err)
			}
			workspace := sdk.ExtensionToolWorkspaceScope{ID: "ws-one", Root: root}
			p := &provider{dataRoot: t.TempDir(), profile: "default"}
			host := &testHost{agent: role}
			if _, err := p.attach(t.Context(), host, workspace, "sess-one", "invocation", root); err != nil {
				t.Fatal(err)
			}
			attached, err := p.attach(t.Context(), host, workspace, "sess-one", "invocation", next)
			if err != nil {
				t.Fatal(err)
			}
			reopened := &provider{dataRoot: p.dataRoot, profile: p.profile}
			binding, err := reopened.loadAttachment(t.Context(), workspace.ID, "sess-one")
			if err != nil || binding != attached || filepath.Base(binding.SpecDir) != "next" || host.annotations != 1 {
				t.Fatalf("%s persisted %+v, annotations = %d, error = %v", role, binding, host.annotations, err)
			}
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
			attachment{Session: "sess-one", Workspace: "ws", Root: root, SpecDir: root}, nil,
		)
		tree, count := buildPanel(&data, "", 0)
		if len(tree.Tabs) != 6 || count != 0 || !slices.Equal(data.Partial, []string{"Session activity"}) ||
			data.ReviewerHasFile["sess-r"] {
			t.Fatalf("partial sources = %v, tabs = %d, needs input = %d", data.Partial, len(tree.Tabs), count)
		}
	})
}
