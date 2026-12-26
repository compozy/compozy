package worktree

import (
	"errors"
	"strings"
	"testing"
)

// Canonical suite: PR templates are selected unambiguously from regular blobs in the base tree.
func TestPRTemplateDetection(t *testing.T) {
	t.Parallel()

	t.Run("Should read the highest-priority regular template from the base tree", func(t *testing.T) {
		t.Parallel()
		runner := &recordingGitRunner{run: func(call gitInvocation) gitResponse {
			switch strings.Join(call.args, " ") {
			case "ls-tree -z main":
				return gitResponse{stdout: []byte(
					"100644 blob abc\t.github/pull_request_template.md\x00" +
						"120000 blob def\tpull_request_template.md\x00",
				)}
			case "show main:.github/pull_request_template.md":
				return gitResponse{stdout: []byte("## Summary\n\nDescribe the change.\n")}
			default:
				return gitResponse{err: errors.New("unexpected template call")}
			}
		}}
		service := NewService(newMemoryWorktreeStore(), runner)
		if got := service.detectPRTemplate(
			t.Context(),
			"/repo",
			"main",
			nil,
		); got != "## Summary\n\nDescribe the change." {
			t.Fatalf("detectPRTemplate() = %q", got)
		}
	})

	t.Run("Should limit tree reads and reuse an immutable base for the same provider", func(t *testing.T) {
		t.Parallel()
		oid := strings.Repeat("a", 40)
		runner := &recordingGitRunner{responses: []gitResponse{
			{stdout: []byte("040000 tree abc\t.GitHub\x00040000 tree def\tsrc\x00")},
			{stdout: []byte("100644 blob abc\t.GitHub/PULL_REQUEST_TEMPLATE.md\x00")},
			{stdout: []byte("Review this change.")},
		}}
		service := NewService(newMemoryWorktreeStore(), runner)
		for range 2 {
			if got := service.detectPRTemplate(t.Context(), "/repo", oid, nil); got != "Review this change." {
				t.Fatalf("template = %q", got)
			}
		}
		calls := runner.invocations()
		if len(calls) != 3 || strings.Join(calls[1].args, " ") != "--literal-pathspecs ls-tree -z "+oid+" -- .GitHub/" {
			t.Fatalf("template reads = %+v", calls)
		}
	})

	t.Run("Should ignore a symlink ahead of a regular executable template", func(t *testing.T) {
		t.Parallel()
		runner := &recordingGitRunner{responses: []gitResponse{
			{stdout: []byte("120000 blob abc\t.github/pull_request_template.md\x00" +
				"100755 blob def\tpull_request_template.md\x00")},
			{stdout: []byte("Use the regular template")},
		}}
		service := NewService(newMemoryWorktreeStore(), runner)
		if got := service.detectPRTemplate(t.Context(), "/repo", "main", nil); got != "Use the regular template" {
			t.Fatalf("regular template = %q", got)
		}
		calls := runner.invocations()
		if len(calls) != 2 || strings.Join(calls[1].args, " ") != "show main:pull_request_template.md" {
			t.Fatalf("regular template reads = %#v", calls)
		}
	})

	t.Run("Should retry incomplete listings at the same commit", func(t *testing.T) {
		t.Parallel()
		oid := strings.Repeat("b", 40)
		runner := &recordingGitRunner{responses: []gitResponse{
			{stdout: make([]byte, maxGitOutputBytes)},
			{stdout: []byte("100644 blob abc\tpull_request_template.md\x00")},
			{stdout: []byte("Recovered template")},
		}}
		service := NewService(newMemoryWorktreeStore(), runner)
		if got := service.detectPRTemplate(t.Context(), "/repo", oid, nil); got != "" {
			t.Fatalf("incomplete template = %q", got)
		}
		if got := service.detectPRTemplate(t.Context(), "/repo", oid, nil); got != "Recovered template" {
			t.Fatalf("retry template = %q", got)
		}
	})

	for _, tc := range []struct {
		name, extra, want string
	}{
		{"read the only nested template", "", "Nested review"},
		{"reject a direct and a nested choice", "100644 blob def\t.github/PULL_REQUEST_TEMPLATE/direct.md\x00", ""},
	} {
		t.Run("Should "+tc.name, func(t *testing.T) {
			t.Parallel()
			runner := &recordingGitRunner{responses: []gitResponse{
				{stdout: []byte("040000 tree abc\t.github\x00")},
				{stdout: []byte("040000 tree abc\t.github/PULL_REQUEST_TEMPLATE\x00")},
				{stdout: []byte("040000 tree abc\t.github/PULL_REQUEST_TEMPLATE/nested\x00" + tc.extra)},
				{stdout: []byte("100644 blob def\t.github/PULL_REQUEST_TEMPLATE/nested/review.md\x00")},
				{stdout: []byte("Nested review")},
			}}
			service := NewService(newMemoryWorktreeStore(), runner)
			if got := service.detectPRTemplate(t.Context(), "/repo", "main", nil); got != tc.want {
				t.Fatalf("template = %q, want %q", got, tc.want)
			}
			if tc.want == "" && len(runner.invocations()) != 4 {
				t.Fatal("ambiguous discovery must inspect the subtree without reading a blob")
			}
		})
	}

	t.Run("Should count unseen fallback directories without revisiting the known template", func(t *testing.T) {
		t.Parallel()
		runner := &recordingGitRunner{responses: []gitResponse{
			{stdout: []byte("040000 tree abc\tPULL_REQUEST_TEMPLATE\x00040000 tree def\tteam\x00")},
			{stdout: []byte("100644 blob abc\tPULL_REQUEST_TEMPLATE/default.md\x00")},
			{stdout: []byte("PULL_REQUEST_TEMPLATE\x00team\x00team/Pull_Request_Template\x00")},
			{stdout: []byte("100644 blob def\tteam/Pull_Request_Template/other.txt\x00")},
		}}
		service := NewService(newMemoryWorktreeStore(), runner)
		if got := service.detectPRTemplate(t.Context(), "/repo", "main", nil); got != "" {
			t.Fatalf("ambiguous fallback template = %q, want abstention", got)
		}
		calls := runner.invocations()
		if len(calls) != 4 || strings.Join(calls[2].args, " ") != "ls-tree -r -d -z --name-only main" ||
			strings.Join(calls[3].args, " ") != "--literal-pathspecs ls-tree -z main -- team/Pull_Request_Template/" {
			t.Fatalf("fallback reads = %+v", calls)
		}
	})

	t.Run("Should abstain when one priority level is ambiguous", func(t *testing.T) {
		t.Parallel()
		runner := &recordingGitRunner{responses: []gitResponse{{stdout: []byte(
			"100644 blob abc\t.github/pull_request_template.md\x00" +
				"100644 blob def\t.github/pull_request_template.txt\x00",
		)}}}
		service := NewService(newMemoryWorktreeStore(), runner)
		if got := service.detectPRTemplate(t.Context(), "/repo", "main", nil); got != "" {
			t.Fatalf("detectPRTemplate(ambiguous) = %q, want abstention", got)
		}
		if len(runner.invocations()) != 1 {
			t.Fatalf("ambiguous template Git calls = %#v, want no blob read", runner.invocations())
		}
	})

	t.Run("Should cap a large template at a valid UTF-8 boundary", func(t *testing.T) {
		t.Parallel()
		content := strings.Repeat("a", prTemplateMaxBytes-1) + "é" + strings.Repeat("b", 50)
		runner := &recordingGitRunner{responses: []gitResponse{
			{stdout: []byte("100644 blob abc\tpull_request_template.md\x00")},
			{stdout: []byte(content)},
		}}
		service := NewService(newMemoryWorktreeStore(), runner)
		got := service.detectPRTemplate(t.Context(), "/repo", "main", nil)
		if len(got) > prTemplateMaxBytes || !strings.HasSuffix(got, "a") {
			t.Fatalf("bounded template length/suffix = %d/%q", len(got), got[len(got)-1:])
		}
	})

	t.Run("Should use provider template paths in declared priority order", func(t *testing.T) {
		t.Parallel()
		runner := &recordingGitRunner{responses: []gitResponse{
			{stdout: []byte(
				"100644 blob abc\t.github/pull_request_template.md\x00" +
					"100644 blob def\t.forge/review.md\x00",
			)},
			{stdout: []byte("Provider-owned template\n")},
		}}
		service := NewService(newMemoryWorktreeStore(), runner)
		got := service.detectPRTemplate(
			t.Context(), "/repo", "main", []string{".forge/review.md"},
		)
		if got != "Provider-owned template" {
			t.Fatalf("detectPRTemplate(provider paths) = %q", got)
		}
		calls := runner.invocations()
		if len(calls) != 2 || strings.Join(calls[1].args, " ") != "show main:.forge/review.md" {
			t.Fatalf("template calls = %#v, want provider path", calls)
		}
	})
}
