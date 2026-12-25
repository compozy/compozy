import * as m from "@compozy/i18n/messages/web_chat";
import { useLocale } from "@compozy/i18n/react";

import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { isRemoteComputerId } from "@/lib/computer-scope";
import { notifyUser } from "@/lib/user-feedback";
import type { FileReference } from "@/systems/files";
import { desktopShellBridge } from "@/systems/os";

/**
 * Turns dropped folders into mentions. Only the desktop app knows the path of a dropped folder, and
 * the path means nothing to a session of another computer. Elsewhere the drop gets one refusal.
 */
export function useComposerFolderDrop(
  workspaceId: string | undefined,
  onReference: ((reference: FileReference) => void) | undefined
): (folders: readonly (File | null)[]) => void {
  const locale = useLocale();
  const computerId = useCurrentComputerId();
  return folders => {
    const paths = isRemoteComputerId(computerId) ? null : folderPaths(folders);
    if (!paths || !workspaceId || !onReference) {
      notifyUser({
        message: m.web_chat_a_folder_cant_be_attached({}, { locale }),
        tone: "error",
      });
      return;
    }
    for (const path of paths) {
      onReference({
        root: { kind: "workspace", workspaceId, computerId },
        path,
        external: true,
        directory: true,
      });
    }
  };
}

/** The path of each folder on this computer; null when one of them has no known path. */
function folderPaths(folders: readonly (File | null)[]): string[] | null {
  const files = desktopShellBridge()?.files;
  const paths: string[] = [];
  for (const folder of folders) {
    const path = folder ? files?.getDroppedFilePath?.(folder) : undefined;
    if (!path) return null;
    paths.push(path);
  }
  return paths;
}
