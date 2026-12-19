"use client";

import * as m from "@compozy/i18n/messages/ui_content";
import { useLocale } from "@compozy/i18n/react";
import * as React from "react";

import { cn } from "../../lib/utils";
import { CodeBlock } from "../custom/code-block";
import { StreamMarkdown, type StreamMarkdownProps } from "../custom/stream-markdown";
import { FileHtmlPreview } from "./file-html-preview";
import { imageDataUrl } from "./image-data-url";
import { parseNotebook, type NotebookCell, type NotebookOutput } from "./notebook-model";

export interface FileNotebookPreviewProps extends Omit<React.ComponentProps<"div">, "children"> {
  /** The `.ipynb` JSON text. */
  text: string;
  /** Rendered when the text is not a readable nbformat 4 notebook. */
  fallback?: React.ReactNode;
  /** Link and image handling for markdown cells and outputs, such as the notebook's directory. */
  markdown?: NotebookMarkdownProps;
}

export type NotebookMarkdownProps = Pick<
  StreamMarkdownProps,
  "components" | "localLinkComponent" | "linkBase"
>;

const OUTPUT_TEXT = "overflow-x-auto px-3 py-2 font-mono text-xs leading-5 whitespace-pre-wrap";

function CellOutput({
  output,
  markdown,
}: {
  output: NotebookOutput;
  markdown: NotebookMarkdownProps | undefined;
}) {
  const locale = useLocale();
  switch (output.kind) {
    case "text":
      return (
        <pre
          data-slot="file-notebook-output"
          data-stream={output.stream}
          className={cn(OUTPUT_TEXT, output.stream === "stderr" && "bg-destructive-tint text-fg")}
        >
          {output.text}
        </pre>
      );
    case "image": {
      const src = imageDataUrl(output.mimeType, output.data);
      return src ? (
        <img
          data-slot="file-notebook-output"
          src={src}
          alt={m.ui_content_cell_output({}, { locale })}
          className="max-w-full px-3 py-2"
        />
      ) : null;
    }
    case "markdown":
      return (
        <StreamMarkdown {...markdown} data-slot="file-notebook-output" className="px-3 py-2">
          {output.text}
        </StreamMarkdown>
      );
    case "html":
      return (
        <FileHtmlPreview
          data-slot="file-notebook-output"
          html={output.html}
          title={m.ui_content_cell_output({}, { locale })}
          className="h-80 flex-none"
        />
      );
    case "error":
      return (
        <pre
          data-slot="file-notebook-output"
          data-error="true"
          className={cn(OUTPUT_TEXT, "bg-destructive-tint text-fg")}
        >
          <strong className="font-semibold text-destructive-ink">{output.name}</strong>
          {output.text ? `\n${output.text}` : null}
        </pre>
      );
  }
}

function Cell({
  cell,
  language,
  markdown,
}: {
  cell: NotebookCell;
  language: string;
  markdown: NotebookMarkdownProps | undefined;
}) {
  if (cell.kind === "markdown") {
    return (
      <div
        data-slot="file-notebook-cell"
        data-cell="markdown"
        className="min-w-0 wrap-anywhere @md/notebook:ps-18"
      >
        <StreamMarkdown {...markdown}>{cell.source}</StreamMarkdown>
      </div>
    );
  }
  if (cell.kind === "raw") {
    return (
      <pre
        data-slot="file-notebook-cell"
        data-cell="raw"
        className={cn(OUTPUT_TEXT, "@md/notebook:ms-18 text-muted-foreground")}
      >
        {cell.source}
      </pre>
    );
  }
  const prompt = `[${cell.executionCount ?? " "}]:`;
  return (
    <div
      data-slot="file-notebook-cell"
      data-cell="code"
      className="flex min-w-0 flex-col gap-1 @md/notebook:flex-row @md/notebook:gap-2"
    >
      <span
        aria-hidden
        className="shrink-0 @md/notebook:w-16 @md/notebook:pt-2.5 @md/notebook:text-end font-mono text-xs text-muted-foreground tabular-nums"
      >
        {prompt}
      </span>
      <div className="flex min-w-0 flex-1 flex-col gap-1">
        <CodeBlock code={cell.source} language={language} density="compact" />
        {cell.outputs.length > 0 ? (
          <div className="flex flex-col overflow-hidden rounded-sm border border-line-soft">
            {cell.outputs.map(output => (
              <CellOutput key={output.id} output={output} markdown={markdown} />
            ))}
          </div>
        ) : null}
      </div>
    </div>
  );
}

/**
 * A Jupyter notebook read-only: markdown cells as prose, code cells highlighted with their
 * execution count, and their saved outputs (text, images, markdown, errors; HTML in a sandbox).
 */
function FileNotebookPreview({
  text,
  fallback = null,
  markdown,
  className,
  ...props
}: FileNotebookPreviewProps) {
  const notebook = React.useMemo(() => parseNotebook(text), [text]);
  if (!notebook) return fallback;
  return (
    <div
      data-slot="file-notebook-preview"
      data-cell-count={notebook.cells.length}
      className={cn(
        "@container/notebook min-h-0 min-w-0 flex-1 overflow-auto bg-canvas",
        className
      )}
      {...props}
    >
      <div className="mx-auto flex max-w-5xl flex-col gap-4 px-3 py-4 @md/notebook:py-6 @md/notebook:pe-6 @md/notebook:ps-2">
        {notebook.cells.map(cell => (
          <Cell key={cell.id} cell={cell} language={notebook.language} markdown={markdown} />
        ))}
      </div>
    </div>
  );
}

export { FileNotebookPreview };
