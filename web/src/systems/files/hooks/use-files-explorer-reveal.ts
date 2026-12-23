import { useState } from "react";

import type { FileViewerTarget } from "../lib/file-viewer-target";

/**
 * What the tree selects and reveals: the open file or folder, or a folder chosen in Go to file.
 * A chosen folder stays revealed until the next open request.
 */
export function useFilesExplorerReveal(target: FileViewerTarget | null) {
  // "Reveal in tree" and a Go to file folder choice ask the tree to reveal the selection again,
  // even after a collapse.
  const [revealCount, setRevealCount] = useState(0);
  const [folder, setFolder] = useState<{ path: string; nonce: number | null } | null>(null);
  const targetPath = target?.kind === "file" ? target.path : null;
  const directory = target?.kind === "directory" && target.path ? `${target.path}/` : null;
  const targetNonce = target?.nonce ?? null;
  const revealedFolder = folder && folder.nonce === targetNonce ? `${folder.path}/` : null;
  const revealAgain = () => setRevealCount(count => count + 1);
  return {
    targetPath,
    targetNonce,
    selectedPath: revealedFolder ?? directory ?? targetPath,
    // A new open request (nonce) or "Reveal in tree" reveals the selection; nothing else does.
    revealKey: `${targetNonce ?? ""}:${revealCount}`,
    revealAgain,
    // Every folder choice is a fresh reveal, even of the same folder after a collapse; a file
    // choice needs none of this, since each open request carries a new target nonce.
    revealFolder: (path: string) => {
      setFolder({ path, nonce: targetNonce });
      revealAgain();
    },
  };
}
