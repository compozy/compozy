import * as m from "@compozy/i18n/messages/files";
import { useLocale } from "@compozy/i18n/react";
import { Button, Kbd, SearchInput, Tooltip, TooltipContent, TooltipTrigger } from "@compozy/ui";
import { ChevronsDownUp, FileSymlink } from "@compozy/ui/icons";

import type { FilesRootRef } from "../adapters/files-api";
import type { FilesExplorerModel } from "../hooks/use-files-explorer";
import { ExplorerPaneSwitch } from "./explorer-pane-switch";
import { FilesViewMenu } from "./files-view-menu";

function HeadAction({
  label,
  shortcut,
  disabled,
  onClick,
  children,
  testId,
}: {
  label: string;
  shortcut?: string;
  disabled?: boolean;
  onClick: () => void;
  children: React.ReactNode;
  testId: string;
}) {
  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <Button
            type="button"
            variant="quiet"
            size="icon-xs"
            aria-label={label}
            disabled={disabled}
            data-testid={testId}
            onClick={onClick}
          />
        }
      >
        {children}
      </TooltipTrigger>
      <TooltipContent>
        {label} {shortcut ? <Kbd>{shortcut}</Kbd> : null}
      </TooltipContent>
    </Tooltip>
  );
}

/**
 * The two bands above the tree: Files ↔ Search with the one action group, then the tree filter.
 * The window head names the root and its branch, so neither repeats here. The bands keep their
 * size while the tree loads.
 */
export function ExplorerHead({
  root,
  explorer,
}: {
  root: FilesRootRef;
  explorer: FilesExplorerModel;
}) {
  const locale = useLocale();

  return (
    <>
      <div className="flex shrink-0 flex-wrap items-center gap-1 px-2 pt-2 pb-1.5">
        <ExplorerPaneSwitch pane={explorer.pane} onPaneChange={explorer.setPane} />
        <div className="ms-auto flex shrink-0 items-center gap-0.5" data-testid="files-actions">
          <HeadAction
            label={m.files_go_to_file_2({}, { locale })}
            shortcut={`${explorer.primaryKey}P`}
            testId="files-go-to-file"
            onClick={explorer.openGoToFile}
          >
            <FileSymlink aria-hidden className="size-3.5" />
          </HeadAction>
          <HeadAction
            label={m.files_collapse_all({}, { locale })}
            disabled={!explorer.canCollapseAll}
            testId="files-collapse-all"
            onClick={explorer.collapseAll}
          >
            <ChevronsDownUp aria-hidden className="size-3.5" />
          </HeadAction>
          <FilesViewMenu
            root={root}
            showIgnored={explorer.showIgnored}
            onShowIgnoredChange={explorer.setShowIgnored}
            changedOnly={explorer.changedOnly}
            onChangedOnlyChange={explorer.setChangedOnly}
            onRefresh={explorer.bridge.refresh}
            onCollapseAll={explorer.canCollapseAll ? explorer.collapseAll : undefined}
          />
        </div>
      </div>
      {explorer.pane === "files" ? (
        <div className="shrink-0 border-b border-line-soft px-2 pb-2">
          <SearchInput
            dir="auto"
            aria-label={m.files_filter_files_2({}, { locale })}
            placeholder={m.files_filter_files({}, { locale })}
            value={explorer.filter}
            onChange={explorer.setFilter}
            data-testid="files-filter"
          />
        </div>
      ) : null}
    </>
  );
}
