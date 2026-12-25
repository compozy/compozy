package cli

import (
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"github.com/rivo/uniseg"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

const (
	wideTableFlagName = "wide"
	humanTableGap     = "  "
	// humanTableTextWidth keeps enough of a shortened text to recognize it.
	humanTableTextWidth = 12
	humanTableCut       = "…"
)

// humanTableLayout fits one table to a terminal. The zero value shows each column at full width,
// which is the output of a pipe and of --wide.
type humanTableLayout struct {
	columns int
	// headers names the columns that a terminal shows. No name means each column with a value.
	headers []string
}

// addWideTableFlag also lets a terminal shorten the table, because only this flag shows it complete.
func addWideTableFlag(cmd *cobra.Command) {
	cmd.Flags().Bool(wideTableFlagName, false, "Show each column at full width in a terminal")
}

// fitTable limits the table of a command with --wide to the columns of its terminal.
func (b outputBundle) fitTable(cmd *cobra.Command, columns int) {
	wide, err := cmd.Flags().GetBool(wideTableFlagName)
	if err != nil || wide || b.layout == nil {
		return
	}
	b.layout.columns = columns
}

// terminalColumns returns zero for each writer that is not a terminal.
func terminalColumns(output io.Writer) int {
	file, ok := output.(*os.File)
	if !ok {
		return 0
	}
	connection, err := file.SyscallConn()
	if err != nil {
		return 0
	}
	columns := 0
	if err := connection.Control(func(descriptor uintptr) {
		if descriptor > uintptr(math.MaxInt) {
			return
		}
		if width, _, sizeErr := term.GetSize(int(descriptor)); sizeErr == nil {
			columns = width
		}
	}); err != nil {
		return 0
	}
	return columns
}

func renderHumanTable(title string, headers []string, rows [][]string) string {
	return humanTableLayout{}.render(title, headers, rows)
}

func (l humanTableLayout) render(title string, headers []string, rows [][]string) string {
	rows = singleLineHumanTableRows(rows)
	if l.columns > 0 {
		headers, rows = l.visibleColumns(headers, rows)
	}
	title, headers = humanTableLabels(title, headers)
	var builder strings.Builder
	if title != "" {
		builder.WriteString(title)
		builder.WriteByte('\n')
		builder.WriteString(strings.Repeat("=", humanTableCellWidth(title)))
		builder.WriteByte('\n')
	}
	if len(headers) == 0 {
		return strings.TrimRight(builder.String(), "\n")
	}

	separators := make([]string, 0, len(headers))
	for _, header := range headers {
		separators = append(separators, strings.Repeat("-", max(3, humanTableCellWidth(header))))
	}

	tableRows := make([][]string, 0, len(rows)+2)
	tableRows = append(tableRows, headers, separators)
	if len(rows) == 0 {
		tableRows = append(tableRows, []string{humanLabel("(empty)")})
	} else {
		tableRows = append(tableRows, rows...)
	}
	widths := humanTableColumnWidths(tableRows)
	if l.columns > 0 {
		l.shortenColumns(widths, headers, rows)
	}
	for _, row := range tableRows {
		writeHumanTableRow(&builder, row, widths)
	}

	return strings.TrimRight(builder.String(), "\n")
}

// visibleColumns removes the columns that this terminal does not show and those without a value.
func (l humanTableLayout) visibleColumns(headers []string, rows [][]string) ([]string, [][]string) {
	visible := make([]int, 0, len(headers))
	for column, header := range headers {
		if len(l.headers) > 0 && !slices.Contains(l.headers, header) {
			continue
		}
		if len(rows) == 0 || slices.ContainsFunc(rows, func(row []string) bool {
			return column < len(row) && row[column] != "" && row[column] != stringOrDash("")
		}) {
			visible = append(visible, column)
		}
	}
	if len(visible) == 0 {
		return headers, rows
	}
	pick := func(row []string) []string {
		cells := make([]string, 0, len(visible))
		for _, column := range visible {
			if column < len(row) {
				cells = append(cells, row[column])
			}
		}
		return cells
	}
	picked := make([][]string, 0, len(rows))
	for _, row := range rows {
		picked = append(picked, pick(row))
	}
	return pick(headers), picked
}

// shortenColumns takes the missing space from the widest text and path columns. A value without a
// space, such as an ID, stays complete because a person copies it into the next command.
func (l humanTableLayout) shortenColumns(widths []int, headers []string, rows [][]string) {
	excess := len(humanTableGap) * (len(widths) - 1)
	for _, width := range widths {
		excess += width
	}
	excess -= l.columns

	limits := make([]int, len(widths))
	for column := range limits {
		limits[column] = widths[column]
		if column < len(headers) && slices.ContainsFunc(rows, func(row []string) bool {
			return column < len(row) && humanTableTextCell(row[column])
		}) {
			limits[column] = min(widths[column], max(humanTableTextWidth, humanTableCellWidth(headers[column])))
		}
	}
	for ; excess > 0; excess-- {
		widest := -1
		for column, width := range widths {
			if width > limits[column] && (widest < 0 || width > widths[widest]) {
				widest = column
			}
		}
		if widest < 0 {
			break
		}
		widths[widest]--
	}
	for _, row := range rows {
		for column, cell := range row {
			row[column] = shortenHumanTableCell(cell, widths[column])
		}
	}
}

// humanTableTextCell reports a sentence, a title or an absolute path. A timestamp has no letters.
func humanTableTextCell(cell string) bool {
	return filepath.IsAbs(cell) || strings.Contains(cell, " ") && strings.ContainsFunc(cell, unicode.IsLetter)
}

// shortenHumanTableCell keeps the start of a text and the end of a path, because these parts tell
// two rows apart.
func shortenHumanTableCell(cell string, width int) string {
	excess := humanTableCellWidth(cell) - width
	if excess <= 0 {
		return cell
	}
	path := filepath.IsAbs(cell)
	keep := width - humanTableCellWidth(humanTableCut)
	used, removed := 0, 0
	var kept strings.Builder
	for rest, state := cell, -1; rest != ""; {
		var cluster string
		var size int
		cluster, rest, size, state = uniseg.FirstGraphemeClusterInString(rest, state)
		if !path {
			if used += size; used > keep {
				break
			}
			kept.WriteString(cluster)
			continue
		}
		if removed += size; removed > excess {
			return humanTableCut + rest
		}
	}
	return strings.TrimRight(kept.String(), " ") + humanTableCut
}

// singleLineHumanTableRows copies the rows. A model or a person writes some cells, and a line break
// or a control character in one of them breaks the table.
func singleLineHumanTableRows(rows [][]string) [][]string {
	lines := make([][]string, 0, len(rows))
	for _, row := range rows {
		cells := slices.Clone(row)
		for column, cell := range cells {
			if strings.ContainsFunc(cell, unicode.IsControl) {
				cells[column] = strings.Join(strings.FieldsFunc(cell, unicode.IsControl), " ")
			}
		}
		lines = append(lines, cells)
	}
	return lines
}

func humanTableColumnWidths(rows [][]string) []int {
	var widths []int
	for _, row := range rows {
		for column, cell := range row {
			if column == len(widths) {
				widths = append(widths, 0)
			}
			widths[column] = max(widths[column], humanTableCellWidth(cell))
		}
	}
	return widths
}

func writeHumanTableRow(builder *strings.Builder, row []string, widths []int) {
	for column, cell := range row {
		if column > 0 {
			builder.WriteString(humanTableGap)
		}
		builder.WriteString(cell)
		if column < len(row)-1 && column < len(widths) {
			builder.WriteString(strings.Repeat(" ", max(0, widths[column]-humanTableCellWidth(cell))))
		}
	}
	builder.WriteByte('\n')
}

func humanTableCellWidth(cell string) int {
	return uniseg.StringWidth(cell)
}
