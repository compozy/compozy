import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/files";
import { tidyMenuTree, type MenuTreeIcon, type MenuTreeNode } from "@compozy/ui";
import {
  AppWindow,
  ChevronsDownUp,
  Code2,
  Copy,
  Download,
  FileText,
  FolderOpen,
  Globe,
  MessageSquarePlus,
  PanelsTopLeft,
  RefreshCw,
  Search,
  Settings2,
  SquareTerminal,
} from "@compozy/ui/icons";
import { AntigravityLogo, CursorLogo } from "@compozy/ui/logos";
import { createElement } from "react";

import type { OpenTarget } from "@/systems/os";

import { copyFileContents, copyFileName, copyFilePath } from "./copy-file-path";
import {
  openTargetActionLabel,
  openTargetLabel,
  type OpenIn,
  type OpenInRequest,
} from "./open-in-targets";

/** What the copy items write. A surface leaves out what it does not know. */
export interface FileMenuCopy {
  /** Root-relative path; absent for the root itself and for a path outside it. */
  relative?: string;
  /** The path on the root's own computer; absent while the root's folder is unknown. */
  absolute?: string;
  name?: string;
  /** The line selected in the viewer: adds `path:12`. */
  line?: number;
  /** The whole text; null while it loads. Absent for a file without a complete text. */
  contents?: string | null;
}

export interface FileMenuShortcuts {
  copyAbsolute: string;
  copyRelative: string;
}

/**
 * The one file menu's inputs. Each verb is present only where it works, so a surface or a later
 * feature adds an item with one argument.
 */
export interface FileMenuInput {
  /** The desktop Open in targets; null where this client cannot open them (a browser tab). */
  openIn: OpenIn | null;
  request: OpenInRequest;
  /** The surface's own open verbs, ahead of the shared ones (Changes: Open in Files). */
  leading?: readonly MenuTreeNode[];
  onOpen?: () => void;
  onOpenInNewTab?: () => void;
  onOpenPreview?: () => void;
  onAddToChat?: () => void;
  copy?: FileMenuCopy;
  /** Shown beside the copy items where the surface answers to them. */
  shortcuts?: FileMenuShortcuts;
  /** Null while it is unknown whether the daemon serves the file; absent when it does not. */
  onDownload?: (() => void) | null;
  onCollapseFolder?: () => void;
  onSearchInFolder?: () => void;
}

/** Brand marks that exist in `@compozy/ui/logos`; other apps use the icon of their kind. */
const TARGET_LOGOS: Readonly<Record<string, MenuTreeIcon>> = {
  cursor: CursorLogo,
  antigravity: AntigravityLogo,
};

export function openTargetIcon(target: OpenTarget): MenuTreeIcon {
  if (Object.hasOwn(TARGET_LOGOS, target.id)) return TARGET_LOGOS[target.id] ?? Code2;
  switch (target.kind) {
    case "reveal":
      return FolderOpen;
    case "terminal":
      return SquareTerminal;
    case "default":
      return AppWindow;
    default:
      return Code2;
  }
}

function action(
  id: string,
  label: string,
  icon: MenuTreeIcon,
  onSelect: (() => void) | undefined,
  hint?: string
): MenuTreeNode[] {
  return onSelect ? [{ kind: "item", id, label, icon, onSelect, ...(hint ? { hint } : {}) }] : [];
}

/** An action whose file is still being read (null) keeps its place, disabled. */
function pendingAction(
  id: string,
  label: string,
  icon: MenuTreeIcon,
  onSelect: (() => void) | null | undefined
): MenuTreeNode[] {
  if (onSelect === undefined) return [];
  return [
    { kind: "item", id, label, icon, disabled: onSelect === null, onSelect: onSelect ?? undefined },
  ];
}

/**
 * The one file menu, in at most four groups: open here, open outside (another app, the file manager,
 * a download), chat, copy. The tree row, the viewer's split button, "…" and path, the tree root's
 * "…" and a Changes file header all render this tree (US-006.AC-2, AC-4, AC-5).
 */
export function fileMenuNodes(input: FileMenuInput, locale = getLocale()): MenuTreeNode[] {
  const { openIn, request } = input;
  return tidyMenuTree([
    ...(input.leading ?? []),
    ...action("open", m.files_open({}, { locale }), FileText, input.onOpen),
    ...action(
      "open-new-tab",
      m.files_open_in_new_tab({}, { locale }),
      PanelsTopLeft,
      input.onOpenInNewTab
    ),
    ...action(
      "collapse-folder",
      m.files_collapse_folder({}, { locale }),
      ChevronsDownUp,
      input.onCollapseFolder
    ),
    ...action(
      "search-in-folder",
      m.files_search_in_folder({}, { locale }),
      Search,
      input.onSearchInFolder
    ),
    { kind: "separator", id: "after-here" },
    ...(openIn ? openInNodes(openIn, request, locale) : []),
    ...action(
      "open-preview",
      m.files_open_preview_in_browser({}, { locale }),
      Globe,
      input.onOpenPreview
    ),
    ...(openIn ? revealNodes(openIn, request, locale) : []),
    ...pendingAction("download", m.files_download({}, { locale }), Download, input.onDownload),
    { kind: "separator", id: "after-outside" },
    ...action(
      "add-to-chat",
      m.files_add_to_chat({}, { locale }),
      MessageSquarePlus,
      input.onAddToChat
    ),
    { kind: "separator", id: "after-chat" },
    ...copyNodes(input.copy ?? {}, input.shortcuts, locale),
  ]);
}

/** Keeps the label on the menu's one axis without a glyph. */
const NoGlyph: MenuTreeIcon = props => createElement("svg", props);

/** The copy group: its first row carries the one copy glyph, so the column does not repeat it. */
function copyNodes(
  { relative, absolute, name, line, contents }: FileMenuCopy,
  shortcuts: FileMenuShortcuts | undefined,
  locale = getLocale()
): MenuTreeNode[] {
  const nodes = [
    ...action(
      "copy-relative-path",
      m.files_copy_relative_path({}, { locale }),
      NoGlyph,
      relative ? () => copyFilePath(relative) : undefined,
      shortcuts?.copyRelative
    ),
    ...action(
      "copy-absolute-path",
      m.files_copy_absolute_path({}, { locale }),
      NoGlyph,
      absolute ? () => copyFilePath(absolute) : undefined,
      shortcuts?.copyAbsolute
    ),
    ...action(
      "copy-name",
      m.files_copy_name({}, { locale }),
      NoGlyph,
      name ? () => copyFileName(name) : undefined
    ),
    ...action(
      "copy-path-with-line",
      m.files_copy_path_with_line({}, { locale }),
      NoGlyph,
      relative && line ? () => copyFilePath(`${relative}:${line}`) : undefined
    ),
    ...pendingAction(
      "copy-contents",
      m.files_copy_contents({}, { locale }),
      NoGlyph,
      contents == null ? contents : () => copyFileContents(contents)
    ),
  ];
  return nodes.map((node, index) => (index === 0 ? { ...node, icon: Copy } : node));
}

function targetNode(
  openIn: OpenIn,
  request: OpenInRequest,
  target: OpenTarget,
  label: string
): MenuTreeNode {
  return {
    kind: "item",
    id: `target-${target.id}`,
    label,
    icon: openTargetIcon(target),
    disabled: openIn.busy,
    onSelect: () => void openIn.open(target, request),
  };
}

function revealNodes(openIn: OpenIn, request: OpenInRequest, locale: Locale): MenuTreeNode[] {
  return openIn.targets.flatMap(target =>
    target.kind === "reveal"
      ? [targetNode(openIn, request, target, openTargetActionLabel(target, locale))]
      : []
  );
}

function openInNodes(openIn: OpenIn, request: OpenInRequest, locale = getLocale()): MenuTreeNode[] {
  // Until the first detection answers, an empty list proves nothing: no Settings shortcut yet.
  if (openIn.loading) {
    return [
      {
        kind: "item",
        id: "finding-editors",
        label: m.files_finding_editors({}, { locale }),
        icon: AppWindow,
        disabled: true,
      },
    ];
  }
  const ofKind = (kind: OpenTarget["kind"]) => openIn.targets.filter(item => item.kind === kind);
  const editors = ofKind("editor");
  // `desktop.editor_command` when set, else the first detected editor: a lead that stays put.
  const lead = editors.find(target => target.id === "configured") ?? editors[0];
  const named = (target: OpenTarget) =>
    targetNode(openIn, request, target, openTargetLabel(target, locale));
  return [
    lead
      ? targetNode(openIn, request, lead, openTargetActionLabel(lead, locale))
      : {
          kind: "item",
          id: "set-editor",
          label: m.files_set_an_editor_in_settings({}, { locale }),
          icon: Settings2,
          onSelect: openIn.openSettings,
        },
    {
      kind: "sub",
      id: "open-in",
      label: m.files_open_in({}, { locale }),
      icon: AppWindow,
      children: [
        ...editors.flatMap(target => (target === lead ? [] : [named(target)])),
        // The default app opens files only; a folder has the terminals and the file manager.
        ...(request.directory ? [] : ofKind("default").map(named)),
        ...ofKind("terminal").map(named),
        { kind: "separator", id: "upkeep" },
        {
          kind: "item",
          id: "refresh",
          label: m.files_refresh_list({}, { locale }),
          icon: RefreshCw,
          onSelect: openIn.refresh,
        },
        {
          kind: "item",
          id: "settings",
          label: m.files_editor_settings({}, { locale }),
          icon: Settings2,
          onSelect: openIn.openSettings,
        },
      ],
    },
  ];
}
