package cli

import (
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/store/storagereport"
	"github.com/spf13/cobra"
)

func newDaemonStorageCommand(deps commandDeps) *cobra.Command {
	return &cobra.Command{
		Use:   "storage",
		Short: "Report local database sizes and sample session content by event type",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			home, err := deps.resolveHome()
			if err != nil {
				return err
			}
			report, err := storagereport.Read(cmd.Context(), home.HomeDir)
			if err != nil {
				return wrapCLIError("cli: read storage report", err)
			}
			return writeCommandOutput(cmd, outputBundle{
				jsonValue: report,
				human:     func() (string, error) { return formatStorageReport(report), nil },
			})
		},
	}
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
		if db.InventoryPartial {
			out.WriteString("  " + humanLabel("Incomplete file inventory.") + "\n")
		}
		for i, sample := range db.Samples {
			fmt.Fprintf(&out, "  "+humanLabel("File %s · database %s · WAL %s · free pages %s × %s")+"\n",
				humanNumber(int64(i+1)), humanBytes(sample.FileBytes), humanBytes(sample.WALBytes),
				humanNumber(sample.FreePages), humanBytes(sample.PageSize))
			if sample.ObjectsSampled {
				out.WriteString("    " + humanLabel("Partial page counts. ≥ indicates a lower bound.") + "\n")
			}
			for _, object := range sample.Objects {
				label := humanLabel("Table")
				if object.Kind == "index" {
					label = humanLabel("Index")
				}
				size := humanBytes(object.Bytes)
				if object.LowerBound {
					size = "≥ " + size
				}
				fmt.Fprintf(&out, "    %s %s  %s\n", label, object.Name, size)
			}
			if sample.ContentSampled {
				out.WriteString("    " + humanLabel("Recent events only.") + "\n")
			}
			for _, entry := range sample.Content {
				fmt.Fprintf(
					&out,
					"    "+humanLabel("Event %s · rows %s · content %s")+"\n",
					entry.Type,
					humanNumber(entry.Rows),
					humanBytes(entry.Bytes),
				)
			}
		}
	}
	return out.String()
}
