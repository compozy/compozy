import * as m from "@compozy/i18n/messages/files";
import { useLocale } from "@compozy/i18n/react";
import {
  Button,
  Kbd,
  ToggleGroup,
  ToggleGroupItem,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@compozy/ui";
import { FileSearch } from "@compozy/ui/icons";

import type { ExplorerPane } from "../hooks/use-files-explorer";

/**
 * The explorer's left-pane switch (`_uiux.md` S12): Files ↔ Search, plus the Go to file
 * button (US-013.AC-1).
 */
export function ExplorerPaneSwitch({
  pane,
  onPaneChange,
  onGoToFile,
  primaryKey,
}: {
  pane: ExplorerPane;
  onPaneChange: (next: ExplorerPane) => void;
  onGoToFile: () => void;
  /** "⌘" or "Ctrl", for the shortcut hints. */
  primaryKey: string;
}) {
  const locale = useLocale();

  return (
    <div className="flex shrink-0 items-center gap-1 px-2 pt-2 pb-1.5">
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
      <div className="flex-1" />
      <Tooltip>
        <TooltipTrigger
          render={
            <Button
              type="button"
              variant="quiet"
              size="icon-xs"
              aria-label={m.files_go_to_file_2({}, { locale })}
              data-testid="files-go-to-file"
              onClick={onGoToFile}
            />
          }
        >
          <FileSearch aria-hidden className="size-3.5" />
        </TooltipTrigger>
        <TooltipContent>
          {m.files_go_to_file_2({}, { locale })} <Kbd>{primaryKey}P</Kbd>
        </TooltipContent>
      </Tooltip>
    </div>
  );
}
