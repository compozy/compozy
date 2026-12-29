package automation

import "testing"

func TestActOwnerWords(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ author, evidence, want string }{
		{"operator", `["form instruction"]`, "form instruction"},
		{"agent", `["chat request"]`, "chat request"},
		{"agent", `[]`, ""},
		{"package", `["event text"]`, ""},
	} {
		words, _, err := actOwnerWords(
			Job{AuthoredBy: tc.author, AuthorWordsJSON: tc.evidence, Prompt: "agent instruction"},
		)
		if err != nil || (tc.want == "" && len(words) != 0) ||
			(tc.want != "" && (len(words) != 1 || words[0] != tc.want)) {
			t.Fatalf("%s evidence = %q, %v", tc.author, words, err)
		}
	}
}
