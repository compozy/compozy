package automation

import "testing"

func TestActOwnerWords(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve the author evidence of the original job", func(t *testing.T) {
		t.Parallel()
		original := Job{AuthoredBy: jobAuthorAgent}
		original.SetAuthorEvidence("first", `["original"]`)
		edited := original
		edited.SetAuthorEvidence("second", `["edited"]`)
		if original.AuthorInstanceID() != "first" || original.AuthorWordsJSON() != `["original"]` ||
			edited.AuthorInstanceID() != "second" || edited.AuthorWordsJSON() != `["edited"]` {
			t.Fatal("editing a copy must preserve the original evidence")
		}
	})
	for _, tc := range []struct{ author, evidence, want string }{
		{"operator", `["form instruction"]`, "form instruction"},
		{"agent", `["chat request"]`, "chat request"},
		{"agent", `[]`, ""},
		{"package", `["event text"]`, ""},
	} {
		job := Job{AuthoredBy: tc.author, Prompt: "agent instruction"}
		job.SetAuthorEvidence("", tc.evidence)
		words, _, err := actOwnerWords(job)
		if err != nil || (tc.want == "" && len(words) != 0) ||
			(tc.want != "" && (len(words) != 1 || words[0] != tc.want)) {
			t.Fatalf("%s evidence = %q, %v", tc.author, words, err)
		}
	}
}
