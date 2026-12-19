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
          <DialogDescription className="sr-only">PDF preview</DialogDescription>
          <DialogTitle className="min-w-0 flex-1 truncate">{document.name}</DialogTitle>
          {preview && (
            <Button
              size="sm"
              variant="outline"
              onClick={() => saveBrowserFile(preview, document.name)}
            >
              Save
            </Button>
          )}
        </DialogHeader>
        {isPending && <Spinner className="m-auto" />}
        {isError && (
          <p role="alert" className="m-auto text-small-body text-muted-foreground">
            The PDF could not load. Open it again from the page.
          </p>
        )}
        {preview && (
          <FilePdfPreview
            blob={preview}
            title={document.name}
            workerFactory={createPdfWorker}
            fallback={
              <p role="alert" className="m-auto text-small-body text-muted-foreground">
                The PDF preview failed. Save the file to open it in another app.
              </p>
            }
          />
        )}
      </DialogContent>
    </Dialog>
  );
}
