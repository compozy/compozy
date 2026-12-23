import * as m from "@compozy/i18n/messages/files";
import { useLocale } from "@compozy/i18n/react";

import { FileHtmlLivePreview, FileHtmlPreview, ToggleGroup, ToggleGroupItem } from "@compozy/ui";
import { ExternalLink, Info, RotateCw } from "@compozy/ui/icons";

import { cn } from "@/lib/utils";

import type { FilesRootRef } from "../adapters/files-api";
import { useHtmlPreviewWidth } from "../hooks/use-file-viewer-mode";
import { useHtmlPreview } from "../hooks/use-html-preview";
import { useOpenHtmlPreview } from "../hooks/use-open-html-preview";
import {
  isExternalLink,
  openExternalLink,
  pathFromRawUrl,
  rawAssetUrl,
  rawDirectoryUrl,
} from "../lib/file-preview";
import {
  HTML_PREVIEW_WIDTHS,
  htmlPreviewPageWidth,
  isHtmlPreviewWidth,
  type HtmlPreviewWidth,
} from "../lib/html-preview";
import { openPreviewLink, recoverBlockedPage } from "../lib/preview-activation";
import { FileViewerMessageState } from "./file-viewer-states";
import { FilesIconButton } from "./files-icon-button";

export interface FileHtmlViewProps {
  root: FilesRootRef;
  path: string;
  /** The markup, for the static form. */
  text: string;
  /** The version of `text`. */
  version: string;
  /** Counts the reader's refreshes. */
  refreshes: number;
  /** Opens another file of the same root, such as a relative link in the static form. */
  onOpenFile?: (path: string) => void;
}

function PreviewToolbar({
  width,
  onWidthChange,
  scale = 1,
  loading,
  onReload,
  onOpen,
}: {
  width: HtmlPreviewWidth;
  onWidthChange: (width: HtmlPreviewWidth) => void;
  scale?: number;
  loading: boolean;
  /** Absent until there is a page to reload. */
  onReload?: () => void;
  onOpen?: () => void;
}) {
  const locale = useLocale();

  const percent = scale.toLocaleString(locale, { style: "percent" });
  return (
    <div
      data-testid="file-html-toolbar"
      className="@container/toolbar flex min-h-9 shrink-0 items-center gap-2 border-b border-line-soft px-2 py-1"
    >
      <ToggleGroup
        size="sm"
        aria-label={m.files_page_width({}, { locale })}
        value={[width]}
        onValueChange={value => {
          if (isHtmlPreviewWidth(value[0])) onWidthChange(value[0]);
        }}
      >
        {HTML_PREVIEW_WIDTHS.map(option => (
          <ToggleGroupItem
            key={option}
            value={option}
            aria-label={
              option === "fit" ? undefined : m.files_value_px_wide({ value: option }, { locale })
            }
            className="tabular-nums aria-pressed:bg-selected"
            data-testid={`file-html-width-${option}`}
          >
            {option === "fit" ? m.files_fit({}, { locale }) : option}
          </ToggleGroupItem>
        ))}
      </ToggleGroup>
      {scale < 1 ? (
        <span
          // In a narrow pane the actions need the room, and the pressed width tells enough.
          className="hidden text-xs text-muted-foreground tabular-nums @2xs/toolbar:inline"
          title={m.files_shown_at_value_of_its_size({ value: percent }, { locale })}
        >
          {percent}
        </span>
      ) : null}
      <div className="ms-auto flex shrink-0 items-center gap-0.5">
        <FilesIconButton
          label={m.files_reload_preview({}, { locale })}
          data-testid="file-html-reload"
          disabled={!onReload}
          onClick={() => onReload?.()}
        >
          <RotateCw aria-hidden className={cn(loading && "app-motion-safe:animate-spin")} />
        </FilesIconButton>
        {onOpen ? (
          <FilesIconButton
            label={m.files_open_preview_in_browser({}, { locale })}
            data-testid="file-html-open"
            onClick={onOpen}
          >
            <ExternalLink aria-hidden />
          </FilesIconButton>
        ) : null}
      </div>
    </div>
  );
}

/** The file without its scripts, for where the daemon serves no page. */
function StaticHtmlView({
  root,
  path,
  text,
  onOpenFile,
}: Omit<FileHtmlViewProps, "version" | "refreshes">) {
  const locale = useLocale();

  return (
    <>
      <p
        role="status"
        data-testid="file-html-static-note"
        className="flex shrink-0 items-center gap-2 border-b border-line-soft px-3 py-1.5 text-xs text-muted-foreground"
      >
        <Info aria-hidden className="size-3.5 shrink-0" />
        {m.files_scripts_are_off_here({}, { locale })}
      </p>
      <FileHtmlPreview
        html={text}
        title={path}
        baseUrl={rawDirectoryUrl(root, path)}
        resolveAssetUrl={url => rawAssetUrl(root, url)}
        onLinkClick={url => {
          const target = pathFromRawUrl(root, url);
          if (target) onOpenFile?.(target);
          else if (isExternalLink(url)) openExternalLink(url);
        }}
        data-testid="file-viewer-html-preview"
      />
    </>
  );
}

/**
 * An HTML file as a page. The daemon serves it isolated from the app, so its scripts run; where
 * the daemon cannot serve it, the file shows without them and says so.
 */
export function FileHtmlView({ version, refreshes, ...file }: FileHtmlViewProps) {
  const locale = useLocale();

  const { root, path } = file;
  const preview = useHtmlPreview(root, path, version, refreshes);
  const [width, setWidth] = useHtmlPreviewWidth();
  const open = useOpenHtmlPreview(root, path);

  switch (preview.kind) {
    case "static":
      return <StaticHtmlView {...file} />;
    case "error":
      return (
        <FileViewerMessageState
          testId="file-html-error"
          title={m.files_couldnt_load_the_preview({}, { locale })}
          onRetry={preview.retry}
        />
      );
    case "loading":
      return (
        <div className="flex min-h-0 flex-1 flex-col" data-testid="file-html-loading" aria-busy>
          <PreviewToolbar width={width} onWidthChange={setWidth} loading onOpen={open} />
          <div className="min-h-0 flex-1 bg-sunken" />
        </div>
      );
    case "live":
      return (
        <FileHtmlLivePreview
          src={preview.url}
          title={path}
          version={preview.version}
          reload={preview.reloads}
          pageWidth={htmlPreviewPageWidth(width)}
          onRevisit={blocked => {
            if (!blocked || !recoverBlockedPage(preview.reload)) preview.verify();
          }}
          onOpenLink={openPreviewLink}
          toolbar={({ loading, scale }) => (
            <PreviewToolbar
              width={width}
              onWidthChange={setWidth}
              scale={scale}
              loading={loading || preview.updating}
              onReload={preview.reload}
              onOpen={open}
            />
          )}
          data-testid="file-html-live"
        />
      );
  }
}
