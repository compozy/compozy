import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/browser";
import {
  Button,
  Dialog,
  DialogContent,
  DialogHeader,
  DialogDescription,
  DialogTitle,
  FilePdfPreview,
  Spinner,
} from "@compozy/ui";
import { createPdfWorker } from "@compozy/ui/lib/pdf-worker";
import { useBrowserPdf } from "../hooks/use-browser-pdf";
import { saveBrowserFile } from "../lib/browser-download";
import type { BrowserScope } from "../types";

interface BrowserPdfDialogProps {
  scope: BrowserScope;
  tabId: string;
  document: { id: string; name: string };
  onClose: () => void;
}

export function BrowserPdfDialog({ scope, tabId, document, onClose }: BrowserPdfDialogProps) {
  const locale = useLocale();

  const { data: preview, isPending, isError } = useBrowserPdf(scope, tabId, document.id);
  return (
    <Dialog
      open
      onOpenChange={open => {
        if (!open) onClose();
      }}
    >
      <DialogContent className="flex h-[85dvh] flex-col sm:max-w-5xl">
        <DialogHeader className="flex-row items-center gap-3 pr-8">
          <DialogDescription className="sr-only">
            {m.browser_pdf_preview({}, { locale })}
          </DialogDescription>
          <DialogTitle className="min-w-0 flex-1 truncate">{document.name}</DialogTitle>
          {preview && (
            <Button
              size="sm"
              variant="outline"
              onClick={() => saveBrowserFile(preview, document.name)}
            >
              {m.browser_save({}, { locale })}
            </Button>
          )}
        </DialogHeader>
        {isPending && <Spinner className="m-auto" />}
        {isError && (
          <p role="alert" className="m-auto text-small-body text-muted-foreground">
            {m.browser_the_pdf_could_not_load_open_it_again({}, { locale })}
          </p>
        )}
        {preview && (
          <FilePdfPreview
            blob={preview}
            title={document.name}
            workerFactory={createPdfWorker}
            fallback={
              <p role="alert" className="m-auto text-small-body text-muted-foreground">
                {m.browser_the_pdf_preview_failed_save_the_file_to({}, { locale })}
              </p>
            }
          />
        )}
      </DialogContent>
    </Dialog>
  );
}
