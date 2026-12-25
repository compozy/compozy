package daemon

import (
	"context"
	"fmt"
	"path/filepath"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/diagnostics"
	extensionpkg "github.com/compozy/compozy/internal/extension"
)

// OrphanedFolderDiagnostics reports the folders that the daemon moved aside
// because no installed extension owns them. The command installs the content again.
func (s *daemonExtensionService) OrphanedFolderDiagnostics(context.Context) ([]contract.DiagnosticItem, error) {
	orphans, err := extensionpkg.ListManagedOrphans(s.homePaths)
	if err != nil {
		return nil, err
	}
	items := make([]contract.DiagnosticItem, 0, len(orphans))
	for _, orphan := range orphans {
		deleteAt := orphan.MovedAt.Add(extensionpkg.ManagedOrphanRetention).Format(time.DateOnly)
		items = append(items, diagnostics.NewItem(diagnostics.ItemSpec{
			ID:       "doctor.extension.orphan." + filepath.Base(orphan.Path),
			Code:     contract.CodeExtensionRuntimeUnavailable,
			Category: contract.CategoryExtension,
			Title:    "Extension folder is not installed",
			Message: fmt.Sprintf(
				"No installed extension owns the folder %q. CompozyOS moved it to %q and deletes it after %s. "+
					"To keep it, install it with the suggested command or move it out of the extensions folder.",
				orphan.Name, orphan.Path, deleteAt,
			),
			Severity:      contract.SeverityWarn,
			DataFreshness: contract.FreshnessLive,
		}, diagnostics.WithSuggestedCommand(fmt.Sprintf("compozy extension install %q", orphan.Path))))
	}
	return items, nil
}
