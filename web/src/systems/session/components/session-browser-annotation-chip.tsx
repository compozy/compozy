import { useState } from "react";
import { Button, Eyebrow, Popover, PopoverContent, PopoverTrigger } from "@compozy/ui";
import { MousePointerClick, X } from "@compozy/ui/icons";
import {
  pendingBrowserAnnotationsStore,
  usePendingBrowserAnnotations,
  type BrowserScope,
  type PendingBrowserAnnotation,
} from "@/systems/browser";
import { sessionAttachmentBytesURL } from "../lib/attachment-url";

export function SessionBrowserAnnotationRail({
  sessionId,
  scope,
}: {
  sessionId: string;
  scope: BrowserScope;
}) {
  const pending = usePendingBrowserAnnotations(sessionId, scope);
  if (!pending.length) return null;
  return (
    <div className="flex min-w-0 flex-wrap gap-2">
      {pending.map(item => (
        <SessionBrowserAnnotationChip key={item.annotation.id} item={item} />
      ))}
    </div>
  );
}

export function SessionBrowserAnnotationChip({ item }: { item: PendingBrowserAnnotation }) {
  const { annotation, targetSessionId, workspaceId, computerId } = item;
  const [failed, setFailed] = useState(false);
  const src =
    annotation.attachment_id && !failed
      ? sessionAttachmentBytesURL(
          workspaceId,
          targetSessionId,
          `compozy://session-attachments/${annotation.attachment_id}`,
          computerId
        )
      : null;
  const count = annotation.elements?.length ?? 0;
  const marks = (annotation.region_count ?? 0) + (annotation.stroke_count ?? 0);
  const summary = [
    count ? `${count} ${count === 1 ? "element" : "elements"}` : null,
    annotation.target_summary || annotation.page_title || "Marked region",
    marks ? `${marks} ${marks === 1 ? "mark" : "marks"}` : null,
  ]
    .filter(Boolean)
    .join(" · ");
  return (
    <div className="inline-flex min-w-0 max-w-full items-center rounded-md bg-surface-2 pr-1">
      <Popover>
        <PopoverTrigger
          render={
            <Button
              type="button"
              variant="ghost"
              className="h-auto! min-w-0 gap-2 py-1.5"
              aria-label={`Inspect ${summary}`}
            />
          }
        >
          {src ? (
            <img
              alt=""
              className="h-7 w-12 shrink-0 rounded-sm object-cover"
              src={src}
              onError={() => setFailed(true)}
            />
          ) : (
            <MousePointerClick />
          )}
          <span className="truncate">{summary}</span>
        </PopoverTrigger>
        <PopoverContent
          side="top"
          align="start"
          className="w-80 space-y-3 overflow-y-auto p-4 wrap-anywhere"
        >
          <Eyebrow>Browser annotation</Eyebrow>
          {src ? (
            <img alt="Annotated page" className="max-h-40 w-full object-contain" src={src} />
          ) : (
            <p className="text-meta text-muted-foreground">No image available</p>
          )}
          <p className="text-body font-medium">{annotation.page_title || annotation.page_url}</p>
          <p className="text-meta text-muted-foreground">{summary}</p>
          <p className="max-h-32 overflow-y-auto text-small-body whitespace-pre-wrap">
            {annotation.comment}
          </p>
          {annotation.style_changes?.map(change => (
            <p
              key={JSON.stringify([change.selector, change.property])}
              className="font-mono text-meta"
            >
              {change.selector} · {change.property} {change.before} → {change.after}
            </p>
          ))}
        </PopoverContent>
      </Popover>
      <Button
        type="button"
        variant="quiet"
        size="icon-xs"
        aria-label={`Remove ${summary}`}
        onClick={() => pendingBrowserAnnotationsStore.remove(targetSessionId, annotation.id, item)}
      >
        <X />
      </Button>
    </div>
  );
}
