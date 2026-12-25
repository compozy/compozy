import * as m from "@compozy/i18n/messages/files";
import { useLocale } from "@compozy/i18n/react";
import type { ComponentProps, ReactNode } from "react";
import { createContext, use } from "react";

import {
  delimiterForPath,
  FileNotebookPreview,
  FileTablePreview,
  MarkdownAnchor,
  StreamMarkdown,
} from "@compozy/ui";

import { cn } from "@/lib/utils";

import type { FilesRootRef } from "../adapters/files-api";
import { filesRootKey } from "../hooks/use-files-search-prefs";
import { type MarkdownLinkScope, useMarkdownLinkScope } from "../hooks/use-markdown-link-scope";
import { rawFileUrl, resolveRelativePath, type TextPreviewKind } from "../lib/file-preview";
import { FileHtmlView } from "./file-html-view";
import { FileViewerMessageState } from "./file-viewer-states";

export interface FileTextPreviewProps {
  kind: Exclude<TextPreviewKind, "svg">;
  root: FilesRootRef;
  path: string;
  text: string;
  /** The version of `text`. A view that loads the file by URL asks for its page when it moves. */
  version: string;
  /** Counts the reader's refreshes, which load such a view again even when nothing changed. */
  refreshes: number;
  /** Opens another file of the same root in the viewer (a relative link). */
  onOpenFile?: (path: string) => void;
}

/** One inset for each document: a first code block or diagram keeps no margin of its own. */
const DOCUMENT = "px-3 py-4 [&>:first-child>:first-child>[data-slot]]:mt-0 @md/document:px-8";

const FRONTMATTER = /^---\r?\n([\s\S]*?)\r?\n---\r?\n?/;

/** YAML frontmatter shows as a fenced block above the prose instead of a stray rule and text. */
function withFrontmatterBlock(text: string): string {
  const match = FRONTMATTER.exec(text);
  if (!match) return text;
  return `\`\`\`yaml\n${match[1]}\n\`\`\`\n\n${text.slice(match[0].length)}`;
}

function Unreadable({ title }: { title: string }) {
  const locale = useLocale();

  return (
    <FileViewerMessageState
      testId="file-viewer-preview-unreadable"
      title={title}
      description={m.files_switch_to_source_to_see_the_file_as({}, { locale })}
    />
  );
}

const MarkdownLinkScopeContext = createContext<MarkdownLinkScope | null>(null);

function PreviewAnchor({
  href,
  onClick: _onClick,
  ...props
}: ComponentProps<typeof MarkdownAnchor>) {
  const scope = use(MarkdownLinkScopeContext);
  return (
    <MarkdownAnchor
      href={href}
      onClick={event => {
        if (scope && typeof href === "string") scope.follow(href, event);
      }}
      {...props}
    />
  );
}

function PreviewLocalLink({ href, children }: { href: string; children: ReactNode }) {
  const scope = use(MarkdownLinkScopeContext);
  return (
    <MarkdownAnchor href={href} onClick={event => scope?.follow(href, event)}>
      {children}
    </MarkdownAnchor>
  );
}

/** Relative images load from the same root through the raw-bytes route; remote ones stay blocked. */
function PreviewImage({ src, alt, title }: ComponentProps<"img">) {
  const locale = useLocale();

  const scope = use(MarkdownLinkScopeContext);
  const label = alt || "image";
  const target = scope && typeof src === "string" ? resolveRelativePath(scope.path, src) : null;
  if (!scope || !target) {
    return (
      <span className="text-muted-foreground italic">
        {m.files_image_label({ label }, { locale })}
      </span>
    );
  }
  return (
    <img
      data-slot="markdown-image"
      src={rawFileUrl(scope.root, target)}
      alt={label}
      title={title}
      className="max-w-full rounded-md"
    />
  );
}

type MarkdownComponents = NonNullable<ComponentProps<typeof StreamMarkdown>["components"]>;

// Streamdown types every override with its loose element props; these read the standard ones.
const PREVIEW_COMPONENTS = { a: PreviewAnchor, img: PreviewImage } as MarkdownComponents;

function dirname(path: string): string {
  const slash = path.lastIndexOf("/");
  return slash < 0 ? "" : path.slice(0, slash);
}

function MarkdownPreview({
  root,
  path,
  text,
  onOpenFile,
}: Omit<FileTextPreviewProps, "kind" | "version" | "refreshes">) {
  const scope = useMarkdownLinkScope(root, path, onOpenFile);
  return (
    <div
      className="@container/document min-h-0 min-w-0 flex-1 overflow-auto bg-canvas"
      data-testid="file-viewer-markdown-preview"
    >
      <MarkdownLinkScopeContext value={scope}>
        <StreamMarkdown
          className={cn("mx-auto max-w-3xl", DOCUMENT)}
          components={PREVIEW_COMPONENTS}
          localLinkComponent={PreviewLocalLink}
          linkBase={dirname(path)}
        >
          {withFrontmatterBlock(text)}
        </StreamMarkdown>
      </MarkdownLinkScopeContext>
    </div>
  );
}

function NotebookPreview({
  root,
  path,
  text,
  onOpenFile,
}: Omit<FileTextPreviewProps, "kind" | "version" | "refreshes">) {
  const locale = useLocale();

  const scope = useMarkdownLinkScope(root, path, onOpenFile);
  return (
    <MarkdownLinkScopeContext value={scope}>
      <FileNotebookPreview
        text={text}
        markdown={{
          components: PREVIEW_COMPONENTS,
          localLinkComponent: PreviewLocalLink,
          linkBase: dirname(path),
        }}
        fallback={<Unreadable title={m.files_this_notebook_cant_be_rendered({}, { locale })} />}
        data-testid="file-viewer-notebook-preview"
      />
    </MarkdownLinkScopeContext>
  );
}

/** The rendered form of a text file whose kind has one (Markdown, HTML, CSV/TSV, Mermaid, notebook). */
export function FileTextPreview({
  kind,
  root,
  path,
  text,
  version,
  refreshes,
  onOpenFile,
}: FileTextPreviewProps) {
  const locale = useLocale();

  switch (kind) {
    case "markdown":
      return <MarkdownPreview root={root} path={path} text={text} onOpenFile={onOpenFile} />;
    case "mermaid":
      return (
        <div
          className="@container/document min-h-0 min-w-0 flex-1 overflow-auto bg-canvas"
          data-testid="file-viewer-mermaid-preview"
        >
          <StreamMarkdown className={DOCUMENT}>{`\`\`\`mermaid\n${text}\n\`\`\``}</StreamMarkdown>
        </div>
      );
    case "html":
      return (
        <FileHtmlView
          key={`${filesRootKey(root)}:${path}`}
          root={root}
          path={path}
          text={text}
          version={version}
          refreshes={refreshes}
          onOpenFile={onOpenFile}
        />
      );
    case "table":
      return (
        <FileTablePreview
          aria-label={path}
          text={text}
          delimiter={delimiterForPath(path)}
          empty={<Unreadable title={m.files_this_file_has_no_rows({}, { locale })} />}
          data-testid="file-viewer-table-preview"
        />
      );
    case "notebook":
      return <NotebookPreview root={root} path={path} text={text} onOpenFile={onOpenFile} />;
  }
}
