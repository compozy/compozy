import * as m from "@compozy/i18n/messages/web_chat";
import { useLocale } from "@compozy/i18n/react";
import type { ReactNode } from "react";

import { cn } from "@/lib/utils";

import { useSessionComposerDrop } from "./hooks/use-session-composer-drop";

export function SessionComposerDropRoot({
  children,
  disabled = false,
  onFiles,
}: {
  children: ReactNode;
  disabled?: boolean;
  /** Takes the dropped files when the composer stages its own; else the assistant-ui composer. */
  onFiles?: (files: readonly File[]) => void;
}) {
  const { isDragging, dropProps } = useSessionComposerDrop({
    disabled,
    ...(onFiles ? { onFiles } : {}),
  });
  return (
    <div className="group/drop relative" data-dragging={isDragging || undefined} {...dropProps}>
      {children}
      <SessionAttachmentDropOverlay visible={isDragging} />
    </div>
  );
}

function SessionAttachmentDropOverlay({ visible }: { visible: boolean }) {
  const locale = useLocale();

  return (
    <div
      data-testid="composer-drop-overlay"
      aria-hidden={!visible}
      className={cn(
        "pointer-events-none absolute inset-0 z-2 hidden place-items-center rounded-lg",
        "border border-dashed border-line-strong bg-canvas/90 p-4 text-center",
        "group-data-[dragging=true]/drop:grid"
      )}
    >
      <div>
        <b className="block text-small-body font-medium text-fg">
          {m.web_chat_drop_files({}, { locale })}
        </b>
        <span className="mt-1 block text-micro text-subtle">
          {m.web_chat_images_pdf_markdown_or_text({}, { locale })}
        </span>
      </div>
    </div>
  );
}
