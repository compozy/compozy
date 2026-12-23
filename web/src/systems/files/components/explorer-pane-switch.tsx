import * as m from "@compozy/i18n/messages/files";
import { useLocale } from "@compozy/i18n/react";
import { ToggleGroup, ToggleGroupItem } from "@compozy/ui";

import type { ExplorerPane } from "../hooks/use-files-explorer";

/** The explorer's left-pane switch (`_uiux.md` S12): Files ↔ Search. */
export function ExplorerPaneSwitch({
  pane,
  onPaneChange,
}: {
  pane: ExplorerPane;
  onPaneChange: (next: ExplorerPane) => void;
}) {
  const locale = useLocale();

  return (
    <ToggleGroup
      size="sm"
      aria-label={m.files_explorer_view({}, { locale })}
      value={[pane]}
      onValueChange={value => {
        const next = value[0];
        if (next === "files" || next === "search") onPaneChange(next);
      }}
      data-testid="files-pane-switch"
    >
      <ToggleGroupItem value="files" data-testid="files-pane-files">
        {m.files_files_2({}, { locale })}
      </ToggleGroupItem>
      <ToggleGroupItem value="search" data-testid="files-pane-search">
        {m.files_search({}, { locale })}
      </ToggleGroupItem>
    </ToggleGroup>
  );
}
