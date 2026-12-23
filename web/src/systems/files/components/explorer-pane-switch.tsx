import * as m from "@compozy/i18n/messages/files";
import { useLocale } from "@compozy/i18n/react";
import { ToggleGroup, ToggleGroupItem } from "@compozy/ui";

import { cn } from "@/lib/utils";

import type { ExplorerPane } from "../hooks/use-files-explorer";

/** The fill of the selected row: the default one is lost on the sunken panel in light. */
const PANE_ITEM = "aria-pressed:bg-selected";

/** The explorer's left-pane switch (`_uiux.md` S12): Files ↔ Search. */
export function ExplorerPaneSwitch({
  pane,
  onPaneChange,
  compact = false,
}: {
  pane: ExplorerPane;
  onPaneChange: (next: ExplorerPane) => void;
  /** Less padding, so longer labels and the actions stay on one line in a narrow panel. */
  compact?: boolean;
}) {
  const locale = useLocale();
  const item = cn(PANE_ITEM, compact && "group-data-[spacing=0]/toggle-group:px-1.5");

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
      <ToggleGroupItem value="files" className={item} data-testid="files-pane-files">
        {m.files_files_2({}, { locale })}
      </ToggleGroupItem>
      <ToggleGroupItem value="search" className={item} data-testid="files-pane-search">
        {m.files_search({}, { locale })}
      </ToggleGroupItem>
    </ToggleGroup>
  );
}
