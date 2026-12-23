import { useAui } from "@assistant-ui/react";
import { useState, type DragEvent } from "react";

import { hasFileReferenceDrag, readFileReferenceDrag, type FileReference } from "@/systems/files";

/** What a drag brings: files to attach, or a row of the Files tree to mention. */
export type ComposerDropKind = "files" | "reference";

/**
 * Dropping on a composer. Files go to the assistant-ui composer, or to `onFiles` when the
 * composer stages its own files (a side chat draft). A row of the Files tree goes to `onReference`;
 * a composer without it leaves that drag alone. `disabled` is about files only: a composer without
 * attachments still takes a mention.
 */
export function useSessionComposerDrop({
  disabled = false,
  onFiles,
  onReference,
}: {
  disabled?: boolean;
  onFiles?: (files: readonly File[]) => void;
  onReference?: (reference: FileReference) => void;
} = {}) {
  const aui = useAui();
  const [drag, setDrag] = useState<{ kind: ComposerDropKind; depth: number } | null>(null);
  const accepts = (kind: ComposerDropKind) =>
    kind === "files" ? !disabled : onReference !== undefined;
  if (drag && !accepts(drag.kind)) setDrag(null);

  const kindOf = (event: DragEvent): ComposerDropKind | null => {
    const types = Array.from(event.dataTransfer?.types ?? []);
    if (types.includes("Files")) return "files";
    return onReference && hasFileReferenceDrag(types) ? "reference" : null;
  };

  const addFiles = (files: File[]) => {
    if (onFiles) {
      onFiles(files);
      return;
    }
    for (const file of files) {
      void aui.composer.addAttachment(file);
    }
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
    event.dataTransfer.dropEffect = accepts(kind) ? "copy" : "none";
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
      addFiles(Array.from(event.dataTransfer.files));
      return;
    }
    const reference = readFileReferenceDrag(event.dataTransfer);
    if (reference) onReference?.(reference);
  };

  return {
    /** What is over the composer now; null for no drag, or one it does not take. */
    dragging: drag && accepts(drag.kind) ? drag.kind : null,
    dropProps: { onDragEnter, onDragOver, onDragLeave, onDrop },
  };
}
