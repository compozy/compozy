import * as m from "@compozy/i18n/messages/web_chat";
import { useLocale } from "@compozy/i18n/react";
import type { ReactNode } from "react";

import { cn } from "@/lib/utils";

import {
  useComposerFileReferences,
  type ComposerFileReferenceTarget,
} from "./hooks/use-composer-file-references";
import { useComposerFolderDrop } from "./hooks/use-composer-folder-drop";
import { useSessionComposerDrop, type ComposerDropKind } from "./hooks/use-session-composer-drop";

type SessionDropVariant = "card" | "pane";

const DROP_ROOT_CLASS: Record<SessionDropVariant, string> = {
  card: "relative",
  pane: "relative flex min-h-0 min-w-0 flex-1 flex-col",
};

// The pane's overlay lies over the controls that float on the transcript.
const DROP_OVERLAY_CLASS: Record<SessionDropVariant, string> = {
  card: "inset-0 z-2",
  pane: "inset-2 z-30",
};

export function SessionComposerDropRoot({
  children,
  disabled = false,
  onFiles,
  fileReferences,
  variant = "card",
}: {
  children: ReactNode;
  /** No attachments now. A mention from the Files tree does not need them. */
  disabled?: boolean;
  /** Takes the dropped files when the composer stages its own; else the assistant-ui composer. */
  onFiles?: (files: readonly File[]) => void;
  /** The session that rows of the Files tree are mentioned to; absent when it takes no text. */
  fileReferences?: ComposerFileReferenceTarget;
  /** `card` wraps a composer; `pane` fills a session's column with its transcript and composer. */
  variant?: SessionDropVariant;
}) {
  const onReference = useComposerFileReferences(fileReferences);
  const onFolders = useComposerFolderDrop(fileReferences?.workspaceId, onReference);
  const { dragging, dropProps, overlayProps } = useSessionComposerDrop({
    disabled,
    onFolders,
    ...(onFiles ? { onFiles } : {}),
    ...(onReference ? { onReference } : {}),
  });
  return (
    <div
      className={cn("group/drop", DROP_ROOT_CLASS[variant])}
      data-dragging={dragging !== null || undefined}
      {...dropProps}
    >
      {children}
      <SessionAttachmentDropOverlay
        className={DROP_OVERLAY_CLASS[variant]}
        kind={dragging}
        {...overlayProps}
      />
    </div>
  );
}

function SessionAttachmentDropOverlay({
  className,
  kind,
  onDragLeave,
}: {
  className: string;
  kind: ComposerDropKind | null;
  onDragLeave: () => void;
}) {
  const locale = useLocale();

  return (
    <div
      data-testid="composer-drop-overlay"
      aria-hidden={kind === null}
      onDragLeave={onDragLeave}
      className={cn(
        // It takes the drag, and its text does not: the pointer leaves it only with the target.
        "absolute hidden place-items-center rounded-lg *:pointer-events-none",
        "border border-dashed border-line-strong bg-canvas/90 p-4 text-center",
        "group-data-[dragging=true]/drop:grid",
        className
      )}
    >
      {kind === "reference" ? (
        <b className="block text-small-body font-medium text-fg">
          {m.web_chat_drop_to_mention({}, { locale })}
        </b>
      ) : (
        <div>
          <b className="block text-small-body font-medium text-fg">
            {m.web_chat_drop_files({}, { locale })}
          </b>
          <span className="mt-1 block text-micro text-subtle">
            {m.web_chat_images_pdf_markdown_or_text({}, { locale })}
          </span>
        </div>
      )}
    </div>
  );
}
