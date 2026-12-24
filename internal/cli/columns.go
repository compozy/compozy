package cli

import (
	"strings"
	"text/tabwriter"
)

// humanColumns prints rows under one line of uppercase headers, with no title and no rule.
func humanColumns(headers []string, rows [][]string) string {
	var b strings.Builder
	table := tabwriter.NewWriter(&b, 0, 0, 2, ' ', 0)
	labels := make([]string, len(headers))
	for i, header := range headers {
		labels[i] = humanLabel(header)
	}
	for _, row := range append([][]string{labels}, rows...) {
		// A strings.Builder never fails.
		_, _ = table.Write([]byte(strings.Join(row, "\t") + "\n"))
	}
	_ = table.Flush()
	return b.String()
}
