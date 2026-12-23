package cases

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/require"
)

func TestCaseTextBounds(t *testing.T) {
	t.Parallel()
	for _, limit := range []int{280, 2000} {
		text := strings.Repeat("ç", limit+1)
		bounded, clipped := BoundText(text, limit)
		require.True(t, clipped)
		require.True(t, utf8.ValidString(bounded))
		require.Equal(t, limit, utf8.RuneCountInString(bounded))
		exact, clipped := BoundText(bounded, limit)
		require.False(t, clipped)
		require.Equal(t, bounded, exact)
	}
	snapshot := flowSnapshot(t, "completed")
	snapshot.Attempts[1].Returned = strings.Repeat("é", 2001)
	value := Assemble(snapshot)
	require.True(t, value.Steps[2].Attempts[0].Truncated)
	require.Equal(t, 2000, utf8.RuneCountInString(value.Steps[2].Attempts[0].Returned))
	require.Equal(t, 2001, utf8.RuneCountInString(snapshot.Attempts[1].Returned))
}
