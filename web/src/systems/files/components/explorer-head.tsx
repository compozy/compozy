import * as m from "@compozy/i18n/messages/files";
import { useLocale } from "@compozy/i18n/react";
import { useState } from "react";

import { Button, Kbd, SearchInput, Tooltip, TooltipContent, TooltipTrigger } from "@compozy/ui";
import { ChevronsDownUp, FileSymlink } from "@compozy/ui/icons";

import { useMeasuredWidth } from "@/hooks/use-measured-width";

import type { FilesRootRef } from "../adapters/files-api";
import type { FilesExplorerModel } from "../hooks/use-files-explorer";
import { ExplorerPaneSwitch } from "./explorer-pane-switch";
import { FilesViewMenu } from "./files-view-menu";

/** Under this width band 1 has no room for three buttons, and "…" takes Collapse all. */
const NARROW_HEAD = 232;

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
 * The window head names the root and its branch, so neither repeats here. Every band of the
 * explorer is 36 px with a hairline under it, on both sides of the splitter, so the lines meet
 * with one open file and with many. The bands keep their size while the tree loads.
 */
export function ExplorerHead({
  root,
  explorer,
}: {
  root: FilesRootRef;
  explorer: FilesExplorerModel;
}) {
  const locale = useLocale();
  const [band, setBand] = useState<HTMLDivElement | null>(null);
  const width = useMeasuredWidth(band);
  const narrow = width !== null && width < NARROW_HEAD;

  return (
    <>
      <div
        ref={setBand}
        className="box-content flex min-h-9 shrink-0 flex-wrap items-center gap-1 border-b border-line-soft px-2"
      >
        <ExplorerPaneSwitch pane={explorer.pane} onPaneChange={explorer.setPane} compact={narrow} />
        <div className="ms-auto flex shrink-0 items-center gap-0.5" data-testid="files-actions">
          <HeadAction
            label={m.files_go_to_file_2({}, { locale })}
            shortcut={`${explorer.primaryKey}P`}
            testId="files-go-to-file"
            onClick={explorer.openGoToFile}
          >
            <FileSymlink aria-hidden className="size-3.5" />
          </HeadAction>
          {narrow ? null : (
            <HeadAction
              label={m.files_collapse_all({}, { locale })}
              disabled={!explorer.canCollapseAll}
              testId="files-collapse-all"
              onClick={explorer.collapseAll}
            >
              <ChevronsDownUp aria-hidden className="size-3.5" />
            </HeadAction>
          )}
          <FilesViewMenu
            root={root}
            showIgnored={explorer.showIgnored}
            onShowIgnoredChange={explorer.setShowIgnored}
            changedOnly={explorer.changedOnly}
            onChangedOnlyChange={explorer.setChangedOnly}
            onRefresh={explorer.bridge.refresh}
            onCollapseAll={narrow && explorer.canCollapseAll ? explorer.collapseAll : undefined}
          />
        </div>
      </div>
      {explorer.pane === "files" ? (
        <div className="box-content flex h-9 shrink-0 items-center border-b border-line-soft px-2">
          <SearchInput
            containerClassName="min-w-0 flex-1"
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
