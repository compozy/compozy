import type { Locale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/browser";
import { useState } from "react";
import {
  Button,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
  Eyebrow,
  Popover,
  PopoverContent,
  PopoverTrigger,
} from "@compozy/ui";
import { MousePointerClick, X } from "@compozy/ui/icons";
import { sessionAttachmentBytesURL } from "@/systems/session/lib/attachment-url";
import type { PendingBrowserAnnotation } from "../types";

export interface BrowserAnnotationChipProps {
  item: PendingBrowserAnnotation;
  onRemove?: (annotationId: string) => void;
  onOpenTab?: (tabId: string) => void;
}
export function BrowserAnnotationChip({ item, onRemove, onOpenTab }: BrowserAnnotationChipProps) {
  const locale = useLocale();

  const { annotation, workspaceId, targetSessionId, computerId } = item;
  const [failed, setFailed] = useState<string>();
  const url = annotation.attachment_id
    ? sessionAttachmentBytesURL(
        workspaceId,
        targetSessionId,
        "compozy://session-attachments/" + annotation.attachment_id,
        computerId
      )
    : null;
  const image = url && failed !== url && !annotation.screenshot_failed ? url : null;
  const title = annotationTitle(annotation, locale);
  return (
    <div className="inline-flex max-w-full items-center rounded-md bg-surface-2 pr-1">
      <Popover>
        <PopoverTrigger
          render={
            <Button
              variant="ghost"
              aria-label={m.browser_inspect_title({ title }, { locale })}
              className="h-auto! min-w-0 gap-2 rounded-md py-1.5"
            />
          }
        >
          {image ? (
            <img
              className="h-8 w-12 rounded-sm object-cover"
              alt=""
              src={image}
              onError={() => setFailed(image)}
            />
          ) : (
            <MousePointerClick />
          )}
          <span className="truncate">{title}</span>
        </PopoverTrigger>
        <PopoverContent
          side="top"
          align="start"
          className="max-h-96 w-80 space-y-3 overflow-auto p-4"
        >
          <Eyebrow>{m.browser_browser_annotation({}, { locale })}</Eyebrow>
          {image ? (
            <img
              alt={annotation.page_title || title}
              className="max-h-48 w-full rounded-md object-contain"
              src={image}
              onError={() => setFailed(image)}
            />
          ) : (
            <p className="text-meta text-muted-foreground">
              {m.browser_no_image_available({}, { locale })}
            </p>
          )}
          <AnnotationDetails annotation={annotation} title={title} onOpenTab={onOpenTab} />
          {annotation.elements?.map(
            ({ component_name, source, selector }, index) =>
              source && (
                <p
                  key={JSON.stringify([selector, index])}
                  className="text-meta text-muted-foreground wrap-anywhere"
                >
                  {component_name || selector} · {source}
                </p>
              )
          )}
        </PopoverContent>
      </Popover>
      {onRemove && (
        <Tooltip>
          <TooltipTrigger
            render={
              <Button
                size="icon-xs"
                variant="quiet"
                aria-label={m.browser_remove_title({ title }, { locale })}
                onClick={() => onRemove(annotation.id)}
              >
                <X />
              </Button>
            }
          />
          <TooltipContent>{m.browser_remove_annotation({}, { locale })}</TooltipContent>
        </Tooltip>
      )}
    </div>
  );
}

function annotationTitle(annotation: PendingBrowserAnnotation["annotation"], locale: Locale) {
  if (annotation.target_summary) return annotation.target_summary;
  const count = annotation.elements?.length ?? 0;
  if (!count) return m.browser_marked_region({}, { locale });
  return (
    count.toLocaleString(locale) +
    (count === 1 ? m.browser_element_2({}, { locale }) : m.browser_elements_2({}, { locale }))
  );
}

function AnnotationDetails({
  annotation,
  title,
  onOpenTab,
}: {
  annotation: PendingBrowserAnnotation["annotation"];
  title: string;
  onOpenTab?: BrowserAnnotationChipProps["onOpenTab"];
}) {
  const locale = useLocale();

  const marks = (annotation.region_count ?? 0) + (annotation.stroke_count ?? 0);
  return (
    <>
      <p className="break-all text-meta">{annotation.page_url}</p>
      <p className="text-body font-medium">{title}</p>
      <p className="whitespace-pre-wrap break-words text-small-body">{annotation.comment}</p>
      {marks > 0 && (
        <p className="text-meta">
          {m.browser_visual_marks({}, { locale })} {marks.toLocaleString(locale)}
        </p>
      )}
      {annotation.style_changes?.map(change => (
        <p key={change.target_id + "-" + change.property} className="break-all font-mono text-meta">
          {change.property} · {change.before} → {change.after}
        </p>
      ))}
      {onOpenTab && (
        <Button size="sm" variant="ghost" onClick={() => onOpenTab(annotation.tab_id)}>
          {m.browser_open_tab({}, { locale })}
        </Button>
      )}
    </>
  );
}
