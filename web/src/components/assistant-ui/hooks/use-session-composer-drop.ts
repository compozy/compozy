import { useAui } from "@assistant-ui/react";
import { useId, useState, type DragEvent } from "react";

import { hasFileReferenceDrag, readFileReferenceDrag, type FileReference } from "@/systems/files";
import { readDroppedFiles } from "@/systems/session/lib/session-dropped-files";

/** What a drag brings: files to attach, or a row of the Files tree to mention. */
export type ComposerDropKind = "files" | "reference";

/**
 * Dropping on a composer, or on the conversation around it. Files go to the assistant-ui composer,
 * or to `onFiles` when the composer stages its own files (a side chat draft). Folders go to
 * `onFolders`: they cannot be attached. A row of the Files tree goes to `onReference`; a composer
 * without it leaves that drag alone. `disabled` is about files only: a composer without attachments
 * still takes a mention.
 */
export function useSessionComposerDrop({
  disabled = false,
  onFiles,
  onFolders,
  onReference,
}: {
  disabled?: boolean;
  onFiles?: (files: readonly File[]) => void;
  onFolders: (folders: readonly (File | null)[]) => void;
  onReference?: (reference: FileReference) => void;
}) {
  const aui = useAui();
  // Marks a drag that began inside this drop target. Browsers fold the type to lower case.
  const ownDragType = `application/x-compozy-drop-${useId()}`.toLowerCase();
  const [drag, setDrag] = useState<{ kind: ComposerDropKind; depth: number } | null>(null);
  const accepts = (kind: ComposerDropKind) =>
    kind === "files" ? !disabled : onReference !== undefined;
  if (drag && !accepts(drag.kind)) setDrag(null);

  const kindOf = (event: DragEvent): ComposerDropKind | null => {
    // React also sends the events of a dialog that this target opened: they are not over it.
    if (!(event.target instanceof Node && event.currentTarget.contains(event.target))) return null;
    const types = Array.from(event.dataTransfer?.types ?? []);
    // The browser offers an image of the conversation as a file, but the conversation has it.
    if (types.includes("Files")) return types.includes(ownDragType) ? null : "files";
    return onReference && hasFileReferenceDrag(types) ? "reference" : null;
  };

  const addFiles = (files: File[]) => {
    if (files.length === 0) return;
    if (onFiles) {
      onFiles(files);
      return;
    }
    for (const file of files) {
      void aui.composer.addAttachment(file);
    }
  };

  const onDragStart = (event: DragEvent<HTMLElement>) => {
    event.dataTransfer.setData(ownDragType, "1");
  };

  const onDragEnter = (event: DragEvent<HTMLElement>) => {
    const kind = kindOf(event);
    if (!kind) return;
    event.preventDefault();
    if (!accepts(kind)) return;
    setDrag(current => ({ kind, depth: (current?.depth ?? 0) + 1 }));
  };

  const onDragOver = (event: DragEvent<HTMLElement>) => {
    const kind = kindOf(event);
    if (!kind) return;
    event.preventDefault();
    const accepted = accepts(kind);
    event.dataTransfer.dropEffect = accepted ? "copy" : "none";
    // A drag that comes back through the margin of the overlay enters no new element.
    if (accepted) setDrag(current => current ?? { kind, depth: 1 });
  };

  const onDragLeave = (event: DragEvent<HTMLElement>) => {
    if (!kindOf(event)) return;
    event.preventDefault();
    setDrag(current =>
      current && current.depth > 1 ? { ...current, depth: current.depth - 1 } : null
    );
  };

  const onDrop = (event: DragEvent<HTMLElement>) => {
    const kind = kindOf(event);
    if (!kind) return;
    event.preventDefault();
    setDrag(null);
    if (!accepts(kind)) return;
    if (kind === "files") {
      const { files, folders } = readDroppedFiles(event.dataTransfer);
      addFiles(files);
      if (folders.length > 0) onFolders(folders);
      return;
    }
    const reference = readFileReferenceDrag(event.dataTransfer);
    if (reference) onReference?.(reference);
  };

  return {
    /** What is over the composer now; null for no drag, or one it does not take. */
    dragging: drag && accepts(drag.kind) ? drag.kind : null,
    dropProps: { onDragStart, onDragEnter, onDragOver, onDragLeave, onDrop },
    /**
     * For the overlay. It covers the target while something is over it, so a drag that leaves the
     * overlay is gone, whatever the transcript removed under the pointer in the meantime.
     */
    overlayProps: { onDragLeave: () => setDrag(null) },
  };
}
