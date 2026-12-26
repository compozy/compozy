package cli

import (
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/store/storagereport"
	"github.com/spf13/cobra"
)

func newDaemonStorageCommand(deps commandDeps) *cobra.Command {
	var full bool
	var kind string
	command := &cobra.Command{
		Use:   "storage",
		Short: "Report local database sizes and sample session content by event type",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if cmd.Flags().Changed("kind") && !full {
				return cliErrorf("cli: --kind requires --full")
			}
			selected := strings.TrimSpace(kind)
			if cmd.Flags().Changed("kind") {
				switch selected {
				case "core", "search", "telemetry", "session", "workspace":
				default:
					return cliErrorf("cli: --kind must be core, telemetry, search, session or workspace")
				}
			}
			home, err := deps.resolveHome()
			if err != nil {
				return err
			}
			options := storagereport.Options{Full: full, Kind: selected}
			format, err := resolveOutputFormat(cmd)
			if err != nil {
				return err
			}
			if full && format == OutputHuman {
				options.Progress = func(group string, current, total int) {
					fmt.Fprintf(
						cmd.ErrOrStderr(),
						humanLabel("Inspecting %s · file %s of %s")+"\n",
						group,
						humanNumber(int64(current)),
						humanNumber(int64(total)),
					)
				}
			}
			report, err := storagereport.Read(cmd.Context(), home.HomeDir, options)
			if err != nil {
				return wrapCLIError("cli: read storage report", err)
			}
			return writeCommandOutput(cmd, outputBundle{
				jsonValue: report,
				human:     func() (string, error) { return formatStorageReport(report), nil },
			})
		},
	}
	command.Flags().BoolVar(&full, "full", false, "Read every database, page and event")
	command.Flags().StringVar(&kind, "kind", "", "Limit --full to core, telemetry, search, session or workspace")
	return command
}

func formatStorageReport(report storagereport.Report) string {
	var out strings.Builder
	out.WriteString(humanLabel("Database storage") + "\n")
	if report.Sampled {
		out.WriteString(humanLabel("Sampled report. Details cover only the files, pages and events read.") + "\n")
	}
	for _, db := range report.Databases {
		fmt.Fprintf(&out, humanLabel("%s · files %s · database %s · WAL %s · inspected %s · unreadable %s")+"\n",
			db.Kind, humanNumber(int64(db.Files)), humanBytes(db.FileBytes), humanBytes(db.WALBytes),
			humanNumber(int64(len(db.Samples))), humanNumber(int64(db.Unreadable)))
		if db.Files > 0 {
			share := fmt.Sprintf("%.2f%%", 100*db.SampleFraction)
			if usePortuguese() {
				share = strings.Replace(share, ".", ",", 1)
			}
			fmt.Fprintf(
				&out,
				"  "+humanLabel("Inspected files cover %s (%s of recorded database and WAL bytes).")+"\n",
				humanBytes(db.SampleBytes),
				share,
			)
		}
		if db.InventoryPartial {
			out.WriteString("  " + humanLabel("Incomplete file inventory.") + "\n")
		}
		if db.Totals.Partial {
			out.WriteString("  " + humanLabel("Partial totals for inspected files.") + "\n")
		}
		if len(db.Samples) == 0 {
			continue
		}
		fmt.Fprintf(
			&out,
			"  "+humanLabel("Total free space in database pages · %s")+"\n",
			humanBytes(db.Totals.FreeBytes),
		)
		writeStorageRows(&out, db.Totals.Objects, db.Totals.Content)
	}
	for _, db := range report.Databases {
		shown := min(len(db.Samples), 8)
		if shown == 0 {
			continue
		}
		fmt.Fprintf(
			&out,
			"\n"+humanLabel("%s · largest files · omitted %s")+"\n",
			db.Kind,
			humanNumber(int64(db.Files-shown)),
		)
		for i, sample := range db.Samples[:shown] {
			fmt.Fprintf(&out, "  "+humanLabel("File %s · database %s · WAL %s · free pages %s × %s")+"\n",
				humanNumber(int64(i+1)), humanBytes(sample.FileBytes), humanBytes(sample.WALBytes),
				humanNumber(sample.FreePages), humanBytes(sample.PageSize))
			if sample.ObjectsSampled {
				out.WriteString(
					"    " + humanLabel(
						"Partial page counts. ≥ indicates a lower bound. Use --full for exact sizes.",
					) + "\n",
				)
			}
			if sample.ContentSampled {
				out.WriteString("    " + humanLabel("Recent events only.") + "\n")
			}
			writeStorageRows(&out, sample.Objects, sample.Content)
		}
	}
	return out.String()
}

func writeStorageRows(out *strings.Builder, objects []storagereport.Object, content []storagereport.Content) {
	for _, object := range objects {
		label := humanLabel("Table")
		if object.Kind == "index" {
			label = humanLabel("Index")
		}
		size := humanBytes(object.Bytes)
		if object.LowerBound {
			size = "≥ " + size
		}
		fmt.Fprintf(out, "    %s %s  %s\n", label, object.Name, size)
	}
	for _, entry := range content {
		fmt.Fprintf(
			out,
			"    "+humanLabel("Event %s · rows %s · content %s")+"\n",
			entry.Type,
			humanNumber(entry.Rows),
			humanBytes(entry.Bytes),
		)
	}
}
