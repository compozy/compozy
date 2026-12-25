import { useLocale } from "@compozy/i18n/react";
import { MenuTreeItems, type MenuTreeHost } from "@compozy/ui";
import { use } from "react";

import { isRemoteComputerId, normalizeComputerId, type ComputerId } from "@/lib/computer-scope";
import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import type { FilesRootRef } from "../adapters/files-api";
import { FilesAddToChatContext } from "../contexts/files-add-to-chat-context";
import { useFileMenuFacts } from "../hooks/use-file-menu-facts";
import { useOpenHtmlPreview } from "../hooks/use-open-html-preview";
import { useOpenIn } from "../hooks/use-open-in";
import { useRootPath } from "../hooks/use-root-path";
import { downloadFile } from "../lib/download-file";
import { fileMenuNodes, type FileMenuInput } from "../lib/file-menu";
import { absolutePath, pathName } from "../lib/file-path";
import { canOpenInTargets, type OpenIn } from "../lib/open-in-targets";

export interface FileMenuItemsProps extends Omit<
  FileMenuInput,
  "openIn" | "onOpenPreview" | "copy" | "onDownload" | "onAddToChat"
> {
  host: MenuTreeHost;
  root: FilesRootRef;
  computerId?: ComputerId;
  /** The Open in targets, when the host already holds them (the viewer's split button). */
  openIn?: OpenIn;
  /** The line selected in the viewer: adds Copy path with line. */
  selectedLine?: number;
}

/**
 * The file menu for one path under `root`: the same tree on every surface. The Open in targets
 * load only in the desktop app and only for local roots (US-012.AC-2, UT-090); a remote root and
 * a browser tab keep the copy, download and folder verbs.
 */
export function FileMenuItems({ root, computerId, openIn, ...props }: FileMenuItemsProps) {
  const effectiveComputerId = useCurrentComputerId(computerId ?? root.computerId);
  // A local root stays as its host wrote it: only a remote one has to name its computer.
  const scoped: FilesRootRef =
    normalizeComputerId(root.computerId) === effectiveComputerId
      ? root
      : { ...root, computerId: effectiveComputerId };
  if (openIn) return <FileMenuTree {...props} root={scoped} openIn={openIn} />;
  if (isRemoteComputerId(effectiveComputerId) || !canOpenInTargets()) {
    return <FileMenuTree {...props} root={scoped} openIn={null} />;
  }
  return <DesktopFileMenuItems {...props} root={scoped} />;
}

type FileMenuTreeProps = Omit<FileMenuItemsProps, "openIn" | "computerId"> & {
  openIn: OpenIn | null;
};

function DesktopFileMenuItems(props: Omit<FileMenuTreeProps, "openIn">) {
  const openIn = useOpenIn(props.root);
  return <FileMenuTree {...props} openIn={openIn} />;
}

function FileMenuTree({ host, root, selectedLine, ...input }: FileMenuTreeProps) {
  const locale = useLocale();

  const path = input.request.path.replace(/\/$/, "");
  const external = input.request.external === true;
  const inRoot = path !== "" && !external;
  const isFile = inRoot && input.request.directory !== true;
  const base = useRootPath(root);
  const addToChat = use(FilesAddToChatContext);
  const onOpenPreview = useOpenHtmlPreview(root, isFile ? path : null);
  const { contents, downloadable } = useFileMenuFacts(root, path, isFile);
  const absolute = external ? path : base === null ? undefined : absolutePath(base, path);
  const nodes = fileMenuNodes(
    {
      ...input,
      onAddToChat: addToChat
        ? () =>
            addToChat({
              root,
              path,
              directory: input.request.directory === true,
              ...(external ? { external } : {}),
            })
        : undefined,
      onOpenPreview,
      copy: {
        relative: inRoot ? path : undefined,
        absolute,
        name: pathName(path || (absolute ?? "")),
        line: selectedLine,
        contents,
      },
      onDownload: downloadable ? () => downloadFile(root, path) : downloadable,
    },
    locale
  );
  return <MenuTreeItems host={host} nodes={nodes} glyph="md" />;
}
