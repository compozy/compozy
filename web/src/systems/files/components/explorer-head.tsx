import * as m from "@compozy/i18n/messages/files";
import { useLocale } from "@compozy/i18n/react";
import { useState } from "react";

import { SearchInput } from "@compozy/ui";
import { ChevronsDownUp, FileSearch } from "@compozy/ui/icons";

import { useMeasuredWidth } from "@/hooks/use-measured-width";

import type { FilesRootRef } from "../adapters/files-api";
import type { FilesExplorerModel } from "../hooks/use-files-explorer";
import { ExplorerPaneSwitch } from "./explorer-pane-switch";
import { FilesIconButton } from "./files-icon-button";
import { FilesViewMenu } from "./files-view-menu";

/** Under this width band 1 has no room for three buttons, and "…" takes Collapse all. */
const NARROW_HEAD = 232;

/**
 * The two bands above the tree: Files ↔ Search with the one action group, then the tree filter.
 * The window head names the root and its branch, so neither repeats here. Every band is 37 px, on
 * both sides of the splitter, so the line under band 1 meets the viewer's and the tree starts level
 * with the file. The filter has no line: it belongs to the rows under it. The bands keep their size
 * while the tree loads.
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
          {/* First in the group, so the other buttons stay in place when it is not there. */}
          {narrow || explorer.pane === "search" ? null : (
            <FilesIconButton
              label={m.files_collapse_all({}, { locale })}
              disabled={!explorer.canCollapseAll}
              data-testid="files-collapse-all"
              onClick={explorer.collapseAll}
            >
              <ChevronsDownUp aria-hidden />
            </FilesIconButton>
          )}
          <FilesIconButton
            label={m.files_go_to_file_2({}, { locale })}
            shortcut={`${explorer.primaryKey}P`}
            data-testid="files-go-to-file"
            onClick={explorer.openGoToFile}
          >
            <FileSearch aria-hidden />
          </FilesIconButton>
          <FilesViewMenu
            root={root}
            showIgnored={explorer.showIgnored}
            onShowIgnoredChange={explorer.setShowIgnored}
            changedOnly={explorer.changedOnly}
            onChangedOnlyChange={explorer.setChangedOnly}
            onRefresh={explorer.bridge.refresh}
            onCollapseAll={
              narrow && explorer.pane === "files" && explorer.canCollapseAll
                ? explorer.collapseAll
                : undefined
            }
          />
        </div>
      </div>
      {explorer.pane === "files" ? (
        <div className="box-content flex h-9 shrink-0 items-center px-2 pb-px">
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
