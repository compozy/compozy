import { useState } from "react";

import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
  MonoId,
  cn,
} from "@compozy/ui";
import { FileText } from "@compozy/ui/icons";

import type { SpecFileEntry } from "./model";

export interface SpecFilesDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  slug: string;
  title: string;
  files: readonly SpecFileEntry[];
}

const STATUS_LABEL: Record<SpecFileEntry["status"], string> = {
  ready: "Ready",
  draft: "Drafting",
  proposed: "Waiting acceptance",
  live: "Live log",
};

/** Inspects spec directory documents (`.compozy/tasks/<slug>/`) without leaving the panel. */
export function SpecFilesDialog({ open, onOpenChange, slug, title, files }: SpecFilesDialogProps) {
  const [selectedName, setSelectedName] = useState<string>(() => files[0]?.name ?? "");
  const activeFile = files.find(file => file.name === selectedName) ?? files[0] ?? null;

  return (
    <Dialog onOpenChange={onOpenChange} open={open}>
      <DialogContent className="gap-0 p-0 sm:max-w-2xl">
        <DialogHeader className="border-b border-line px-5 py-4">
          <DialogTitle>{title} spec files</DialogTitle>
          <DialogDescription className="flex items-center gap-1.5">
            <span>Spec directory</span>
            <MonoId value={`.compozy/tasks/${slug}/`} />
          </DialogDescription>
        </DialogHeader>

        <div className="grid min-h-[280px] grid-cols-[190px_minmax(0,1fr)] divide-x divide-line">
          <nav aria-label="Spec documents" className="flex flex-col gap-0.5 bg-sunken p-2">
            {files.map(file => {
              const selected = activeFile?.name === file.name;
              return (
                <button
                  aria-current={selected ? "true" : undefined}
                  className={cn(
                    "flex items-center gap-2 rounded-sm px-2.5 py-1.5 text-left text-micro outline-none",
                    "transition-colors duration-fast focus-visible:shadow-focus-ring",
                    selected
                      ? "bg-selected font-medium text-fg-strong"
                      : "text-fg hover:bg-surface-2"
                  )}
                  key={file.name}
                  onClick={() => setSelectedName(file.name)}
                  type="button"
                >
                  <FileText
                    aria-hidden="true"
                    className="size-3.5 shrink-0 text-muted-foreground"
                  />
                  <span className="min-w-0 flex-1 truncate font-mono">{file.name}</span>
                </button>
              );
            })}
          </nav>

          <div className="flex min-w-0 flex-col gap-2.5 p-4">
            {activeFile ? (
              <>
                <div className="flex items-baseline justify-between gap-2">
                  <MonoId className="font-medium text-fg-strong" value={activeFile.name} />
                  <span className="text-micro text-subtle">{STATUS_LABEL[activeFile.status]}</span>
                </div>
                <p className="m-0 text-small-body text-muted-foreground">{activeFile.summary}</p>
                <pre className="m-0 overflow-x-auto rounded-md border border-line-soft bg-sunken p-3 font-mono text-micro leading-relaxed whitespace-pre-wrap text-fg">
                  {activeFile.excerpt}
                </pre>
              </>
            ) : (
              <p className="m-0 text-small-body text-muted-foreground">
                No spec files written yet.
              </p>
            )}
          </div>
        </div>
      </DialogContent>
    </Dialog>
  );
}
