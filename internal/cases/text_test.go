package cases

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestCaseTextBounds(t *testing.T) {
	t.Parallel()
	for _, limit := range []int{280, 2000} {
		text := strings.Repeat("ç", limit+1)
		bounded, clipped := BoundText(text, limit)
		if actual := clipped; !actual {
			t.Fatalf("clipped = %v, want true", actual)
		}
		if actual := utf8.ValidString(bounded); !actual {
			t.Fatalf("utf8.ValidString(bounded) = %v, want true", actual)
		}
		if actual := utf8.RuneCountInString(bounded); actual != limit {
			t.Fatalf("utf8.RuneCountInString(bounded) = %#v, want %#v", actual, limit)
		}
		exact, clipped := BoundText(bounded, limit)
		if actual := clipped; actual {
			t.Fatalf("clipped = %v, want false", actual)
		}
		if actual := exact; actual != bounded {
			t.Fatalf("exact = %#v, want %#v", actual, bounded)
		}
	}
	snapshot := flowSnapshot(t, "completed")
	snapshot.Attempts[1].Returned = strings.Repeat("é", 2001)
	value := Assemble(&snapshot)
	if actual := value.Steps[2].Attempts[0].Truncated; !actual {
		t.Fatalf("value.Steps[2].Attempts[0].Truncated = %v, want true", actual)
	}
	if actual := utf8.RuneCountInString(value.Steps[2].Attempts[0].Returned); actual != 2000 {
		t.Fatalf("utf8.RuneCountInString(value.Steps[2].Attempts[0].Returned) = %#v, want %#v", actual, 2000)
	}
	if actual := utf8.RuneCountInString(snapshot.Attempts[1].Returned); actual != 2001 {
		t.Fatalf("utf8.RuneCountInString(snapshot.Attempts[1].Returned) = %#v, want %#v", actual, 2001)
	}
}
