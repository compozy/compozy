import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/files";
import { useLocale } from "@compozy/i18n/react";
import { useRef, useState } from "react";

import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuTrigger,
  type MenuTreeNode,
} from "@compozy/ui";
import {
  Code2,
  Columns2,
  Ellipsis,
  Eye,
  FolderTree,
  Hash,
  RefreshCw,
  WrapText,
} from "@compozy/ui/icons";

import type { FilesRootRef } from "../adapters/files-api";
import { FILE_VIEWER_MODES, fileViewerModeLabel } from "../lib/file-viewer-modes";
import {
  copyPathShortcuts,
  goToLineShortcutLabel,
  wrapShortcutLabel,
} from "../lib/files-shortcuts";
import type { FileViewerControls } from "./file-viewer-header";
import { FilesIconButton } from "./files-icon-button";
import { FileMenuItems } from "./open-in-menu-items";

const MODE_ICONS = { source: Code2, preview: Eye, split: Columns2 } as const;

export interface FileViewerActionsMenuProps {
  root: FilesRootRef;
  path: string;
  controls: FileViewerControls;
  refreshing: boolean;
  onRefresh: () => void;
  onRevealInTree?: () => void;
}

/** The view modes, for a header with no room for its own switch. */
function modeNodes({ mode, onModeChange }: FileViewerControls, locale: Locale): MenuTreeNode[] {
  if (!mode || !onModeChange) return [];
  return [
    ...FILE_VIEWER_MODES.map((value): MenuTreeNode => ({
      kind: "item",
      id: `mode-${value}`,
      label: fileViewerModeLabel(value, locale),
      icon: MODE_ICONS[value],
      checked: value === mode,
      onSelect: () => onModeChange(value),
    })),
    { kind: "separator", id: "after-modes" },
  ];
}

/** What the viewer does with the open file, ahead of the shared file menu. */
function viewerNodes(
  {
    controls: { wrap = false, onWrapChange, onGoToLine },
    refreshing,
    onRefresh,
    onRevealInTree,
  }: FileViewerActionsMenuProps,
  locale: Locale
): MenuTreeNode[] {
  const nodes: MenuTreeNode[] = [];
  if (onWrapChange) {
    nodes.push({
      kind: "item",
      id: "wrap",
      label: m.files_word_wrap({}, { locale }),
      icon: WrapText,
      hint: wrapShortcutLabel(),
      toggled: wrap,
      onSelect: () => onWrapChange(!wrap),
    });
  }
  if (onGoToLine) {
    nodes.push({
      kind: "item",
      id: "go-to-line",
      label: m.files_go_to_line_2({}, { locale }),
      icon: Hash,
      hint: goToLineShortcutLabel(),
      testId: "file-viewer-go-to-line",
      onSelect: onGoToLine,
    });
  }
  if (onRevealInTree) {
    nodes.push({
      kind: "item",
      id: "reveal-in-tree",
      label: m.files_reveal_in_tree({}, { locale }),
      icon: FolderTree,
      testId: "file-viewer-reveal",
      onSelect: onRevealInTree,
    });
  }
  nodes.push(
    {
      kind: "item",
      id: "refresh",
      label: m.files_refresh({}, { locale }),
      icon: RefreshCw,
      disabled: refreshing,
      onSelect: onRefresh,
    },
    { kind: "separator", id: "after-viewer" }
  );
  return nodes;
}

/** The menu's rows. `onGoToLine` replaces the one in `controls`, for the menu's focus rule. */
function FileViewerMenuItems({
  offersModes,
  onGoToLine,
  ...props
}: FileViewerActionsMenuProps & { offersModes: boolean; onGoToLine?: () => void }) {
  const locale = useLocale();
  const { root, path } = props;
  const controls = { ...props.controls, onGoToLine };
  return (
    <FileMenuItems
      host="dropdown"
      root={root}
      request={{ path, line: controls.line }}
      selectedLine={controls.line}
      shortcuts={copyPathShortcuts()}
      leading={[
        ...(offersModes ? modeNodes(controls, locale) : []),
        ...viewerNodes({ ...props, controls }, locale),
      ]}
    />
  );
}

/** Every action of the viewer in one "…" menu, then the shared file menu; the narrow header's only one. */
export function FileViewerActionsMenu(props: FileViewerActionsMenuProps) {
  const { onGoToLine } = props.controls;
  const locale = useLocale();
  // Go to line opens an input that takes focus, so closing the menu must not take it back.
  const goingToLine = useRef(false);
  const narrowHead = useRef<HTMLSpanElement>(null);
  const [offersModes, setOffersModes] = useState(false);
  const goToLine = onGoToLine
    ? () => {
        goingToLine.current = true;
        onGoToLine();
      }
    : undefined;
  return (
    <DropdownMenu
      onOpenChange={open => {
        if (!open) return;
        goingToLine.current = false;
        const marker = narrowHead.current;
        setOffersModes(marker !== null && getComputedStyle(marker).display !== "none");
      }}
    >
      {/* Shown exactly while the header hides its mode switch, so no width is named twice. */}
      <span ref={narrowHead} aria-hidden className="absolute size-0 @md/head:hidden" />
      <DropdownMenuTrigger
        render={
          <FilesIconButton
            label={m.files_more_actions({}, { locale })}
            aria-busy={props.refreshing || undefined}
            data-testid="file-viewer-more"
          >
            <Ellipsis aria-hidden />
          </FilesIconButton>
        }
      />
      <DropdownMenuContent align="end" className="w-auto" finalFocus={() => !goingToLine.current}>
        <FileViewerMenuItems {...props} offersModes={offersModes} onGoToLine={goToLine} />
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
