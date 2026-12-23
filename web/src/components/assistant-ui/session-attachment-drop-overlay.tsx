import * as m from "@compozy/i18n/messages/web_chat";
import { useLocale } from "@compozy/i18n/react";
import type { ReactNode } from "react";

import { cn } from "@/lib/utils";

import {
  useComposerFileReferences,
  type ComposerFileReferenceTarget,
} from "./hooks/use-composer-file-references";
import { useSessionComposerDrop, type ComposerDropKind } from "./hooks/use-session-composer-drop";

export function SessionComposerDropRoot({
  children,
  disabled = false,
  onFiles,
  fileReferences,
}: {
  children: ReactNode;
  /** No attachments now. A mention from the Files tree does not need them. */
  disabled?: boolean;
  /** Takes the dropped files when the composer stages its own; else the assistant-ui composer. */
  onFiles?: (files: readonly File[]) => void;
  /** The session that rows of the Files tree are mentioned to; absent when it takes no text. */
  fileReferences?: ComposerFileReferenceTarget;
}) {
  const onReference = useComposerFileReferences(fileReferences);
  const { dragging, dropProps } = useSessionComposerDrop({
    disabled,
    ...(onFiles ? { onFiles } : {}),
    ...(onReference ? { onReference } : {}),
  });
  return (
    <div
      className="group/drop relative"
      data-dragging={dragging !== null || undefined}
      {...dropProps}
    >
      {children}
      <SessionAttachmentDropOverlay kind={dragging} />
    </div>
  );
}

function SessionAttachmentDropOverlay({ kind }: { kind: ComposerDropKind | null }) {
  const locale = useLocale();

  return (
    <div
      data-testid="composer-drop-overlay"
      aria-hidden={kind === null}
      className={cn(
        "pointer-events-none absolute inset-0 z-2 hidden place-items-center rounded-lg",
        "border border-dashed border-line-strong bg-canvas/90 p-4 text-center",
        "group-data-[dragging=true]/drop:grid"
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
