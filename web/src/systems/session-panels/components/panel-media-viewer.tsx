import * as m from "@compozy/i18n/messages/panels";
import { useLocale } from "@compozy/i18n/react";
import {
  Button,
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  hasKeyModifier,
} from "@compozy/ui";
import { AlertCircle, ArrowLeft, ArrowRight, RefreshCw } from "@compozy/ui/icons";
import { useState, type KeyboardEvent, type ReactNode } from "react";

/** One image of the full-size viewer. A null `src` is a reference the host refused to load. */
export interface PanelMediaViewerItem {
  id: string;
  src: string | null;
  caption: string;
  width?: number;
  height?: number;
}

export interface PanelMediaViewerProps<T extends PanelMediaViewerItem = PanelMediaViewerItem> {
  open: boolean;
  /** The group the images belong to, such as a series title. */
  title?: string;
  items: readonly T[];
  index: number;
  onIndexChange: (next: number) => void;
  onOpenChange: (open: boolean) => void;
  /** Loads a failed image again. Without it, a failed image shows no Retry. */
  onRetry?: (item: T) => void;
  /** Extra facts beside the group title, such as an author and a time. */
  renderDescription?: (item: T) => ReactNode;
  /** Actions before Previous and Next, such as a jump to the source message. */
  renderActions?: (item: T, index: number) => ReactNode;
}

function FailedStage({ caption, onRetry }: { caption: string; onRetry?: () => void }) {
  const locale = useLocale();

  return (
    <div
      className="flex size-full flex-col items-center justify-center gap-3 p-8 text-center"
      data-testid="panel-media-viewer-failed"
    >
      <AlertCircle aria-hidden="true" className="size-6 text-destructive" />
      <div className="flex max-w-md flex-col gap-1">
        <p className="m-0 text-item-title font-medium text-fg-strong">
          {m.panels_couldnt_load_this_image({}, { locale })}
        </p>
        <p className="m-0 text-small-body text-muted-foreground">{caption}</p>
      </div>
      {onRetry ? (
        <Button onClick={onRetry} size="sm" type="button" variant="secondary">
          <RefreshCw aria-hidden="true" className="size-3.5" />
          {m.panels_retry({}, { locale })}
        </Button>
      ) : null}
    </div>
  );
}

/**
 * The full-size image viewer (US-024 AC-3): one image at a time, contained in a large dialog,
 * with Previous and Next. Arrow keys step, Home and End go to the ends. A failed image shows a
 * failure plate with Retry.
 */
export function PanelMediaViewer<T extends PanelMediaViewerItem>({
  open,
  title,
  items,
  index,
  onIndexChange,
  onOpenChange,
  onRetry,
  renderDescription,
  renderActions,
}: PanelMediaViewerProps<T>) {
  const locale = useLocale();

  const [failedSrc, setFailedSrc] = useState<string | null>(null);
  const total = items.length;
  const safeIndex = total > 0 ? Math.max(0, Math.min(index, total - 1)) : 0;
  const item = items[safeIndex];
  if (!item) return null;
  const failed = item.src === null || failedSrc === item.src;

  const step = (next: number) => {
    if (next >= 0 && next < total && next !== safeIndex) onIndexChange(next);
  };
  const onKeyDown = (event: KeyboardEvent<HTMLDivElement>) => {
    if (hasKeyModifier(event)) return;
    if (event.target instanceof HTMLElement && event.target.closest("input, textarea, select"))
      return;
    const target =
      event.key === "ArrowLeft"
        ? safeIndex - 1
        : event.key === "ArrowRight"
          ? safeIndex + 1
          : event.key === "Home"
            ? 0
            : event.key === "End"
              ? total - 1
              : null;
    if (target === null) return;
    event.preventDefault();
    step(target);
  };

  return (
    <Dialog onOpenChange={onOpenChange} open={open}>
      <DialogContent
        className="flex h-[90vh] max-h-[90vh] w-[90vw] max-w-[90vw] flex-col sm:max-w-[90vw]"
        data-testid="panel-media-viewer"
        onKeyDown={onKeyDown}
        unframed
      >
        <DialogHeader className="gap-1.5 pr-12" variant="ruled">
          <div className="flex items-baseline gap-2">
            <DialogTitle className="min-w-0 wrap-anywhere leading-snug">{item.caption}</DialogTitle>
            <span className="shrink-0 text-micro text-subtle tabular-nums">
              {safeIndex + 1} {m.panels_of({}, { locale })} {total}
            </span>
          </div>
          <DialogDescription className="flex flex-wrap items-center gap-x-2 gap-y-1 text-micro wrap-anywhere text-muted-foreground">
            {title ? <span className="font-medium text-fg-2">{title}</span> : null}
            {renderDescription?.(item)}
          </DialogDescription>
        </DialogHeader>

        <div className="flex min-h-0 flex-1 items-center justify-center overflow-hidden bg-sunken p-4">
          {failed ? (
            <FailedStage
              caption={item.caption}
              onRetry={
                onRetry && item.src !== null
                  ? () => {
                      setFailedSrc(null);
                      onRetry(item);
                    }
                  : undefined
              }
            />
          ) : (
            <img
              alt={item.caption}
              className="block size-full object-contain"
              data-testid="panel-media-viewer-image"
              decoding="async"
              height={item.width && item.height ? item.height : undefined}
              onError={() => setFailedSrc(item.src)}
              src={item.src ?? undefined}
              width={item.width && item.height ? item.width : undefined}
            />
          )}
        </div>

        <DialogFooter className="items-center justify-between sm:justify-between" variant="ruled">
          <div className="flex flex-wrap items-center gap-1.5">
            {renderActions?.(item, safeIndex)}
          </div>
          <div className="flex items-center gap-1.5">
            <Button
              aria-keyshortcuts="ArrowLeft"
              disabled={safeIndex <= 0}
              onClick={() => step(safeIndex - 1)}
              size="sm"
              type="button"
              variant="secondary"
            >
              <ArrowLeft aria-hidden="true" className="size-3.5" />
              {m.panels_previous({}, { locale })}
            </Button>
            <Button
              aria-keyshortcuts="ArrowRight"
              disabled={safeIndex >= total - 1}
              onClick={() => step(safeIndex + 1)}
              size="sm"
              type="button"
              variant="secondary"
            >
              {m.panels_next({}, { locale })}
              <ArrowRight aria-hidden="true" className="size-3.5" />
            </Button>
          </div>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
