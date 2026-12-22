import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/browser";
import { useState } from "react";
import {
  Button,
  FilePdfPreview,
  Spinner,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@compozy/ui";
import { Download, Minus, Plus, X, type LucideIcon } from "@compozy/ui/icons";
import { createPdfWorker } from "@compozy/ui/lib/pdf-worker";

export interface BrowserPdfViewProps {
  name: string;
  /** The document. It is not here while it loads, or after a failure. */
  file?: Blob;
  failed?: boolean;
  onDownload: () => void;
  onRetry?: () => void;
  onClose?: () => void;
}

const zoomStep = 25;
const zoomLimits = { min: 50, max: 200 };

function BarAction({
  icon: Icon,
  label,
  disabled,
  onClick,
}: {
  icon: LucideIcon;
  label: string;
  disabled?: boolean;
  onClick: () => void;
}) {
  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <Button
            size="icon-sm"
            variant="quiet"
            aria-label={label}
            disabled={disabled}
            onClick={onClick}
          />
        }
      >
        <Icon aria-hidden="true" />
      </TooltipTrigger>
      <TooltipContent>{label}</TooltipContent>
    </Tooltip>
  );
}

/** A PDF in the page area. */
export function BrowserPdfView({
  name,
  file,
  failed,
  onDownload,
  onRetry,
  onClose,
}: BrowserPdfViewProps) {
  const locale = useLocale();

  const [zoom, setZoom] = useState(100);
  return (
    <section aria-label={name} className="flex size-full min-h-0 flex-col bg-canvas">
      <div className="flex h-10 shrink-0 items-center gap-1 border-b border-line px-3 text-small-body">
        <span className="min-w-0 flex-1 truncate" title={name}>
          <bdi>{name}</bdi>
        </span>
        {file && (
          <>
            <BarAction
              icon={Minus}
              label={m.browser_zoom_out({}, { locale })}
              disabled={zoom <= zoomLimits.min}
              onClick={() => setZoom(zoom - zoomStep)}
            />
            <output className="w-11 text-center text-meta tabular-nums">
              {(zoom / 100).toLocaleString(locale, { style: "percent" })}
            </output>
            <BarAction
              icon={Plus}
              label={m.browser_zoom_in_label({}, { locale })}
              disabled={zoom >= zoomLimits.max}
              onClick={() => setZoom(zoom + zoomStep)}
            />
            <Button size="sm" variant="secondary" className="ml-2" onClick={onDownload}>
              <Download aria-hidden="true" />
              {m.browser_download({}, { locale })}
            </Button>
          </>
        )}
        {onClose && (
          <BarAction icon={X} label={m.browser_close_pdf({}, { locale })} onClick={onClose} />
        )}
      </div>
      {file && (
        <FilePdfPreview
          blob={file}
          title={name}
          zoom={zoom}
          workerFactory={createPdfWorker}
          fallback={
            <p role="alert" className="m-auto p-4 text-small-body text-muted-foreground">
              {m.browser_the_pdf_preview_failed_save_the_file_to({}, { locale })}
            </p>
          }
        />
      )}
      {failed && (
        <div className="m-auto flex flex-col items-center gap-3 p-4">
          <p role="alert" className="text-small-body text-muted-foreground">
            {m.browser_the_pdf_could_not_load_open_it_again({}, { locale })}
          </p>
          {onRetry && (
            <Button size="sm" variant="secondary" onClick={onRetry}>
              {m.browser_retry({}, { locale })}
            </Button>
          )}
        </div>
      )}
      {!file && !failed && <Spinner className="m-auto" />}
    </section>
  );
}
