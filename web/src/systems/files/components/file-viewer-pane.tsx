import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/files";
import { useLocale } from "@compozy/i18n/react";
import { useQuery } from "@tanstack/react-query";
import { lazy, Suspense, useState, type ReactNode } from "react";

import { FileImagePreview, FileMediaPreview } from "@compozy/ui";
import { Info } from "@compozy/ui/icons";

import type { FileContentResponse, FilesRootRef } from "../adapters/files-api";
import { copyFilePath } from "../lib/copy-file-path";
import { mediaPreviewKind, rawFileUrl, textPreviewKind } from "../lib/file-preview";
import { formatFileSize } from "@/lib/format-file-size";
import { FILE_TEXT_LIMIT } from "../lib/file-text-limit";
import { fileViewerStale, fileViewerState, type FileViewerState } from "../lib/file-viewer-state";
import type { FileViewerTarget, ViewerFindSeed } from "../lib/file-viewer-target";
import { fileContentOptions } from "../lib/query-options";
import { FileExitActions } from "./file-viewer-exits";
import { FileViewerHeader, type FileViewerControls } from "./file-viewer-header";
import {
  FileViewerBinaryState,
  FileViewerImageTooLargeState,
  FileViewerLoadingState,
  FileViewerMessageState,
  FileViewerNotFoundState,
  FileViewerOutsideState,
  FileViewerSelectState,
  FileViewerSensitiveState,
} from "./file-viewer-states";
import { FileTextView } from "./file-text-view";
import { OpenInButton } from "./open-in-button";

export interface FileViewerPaneProps {
  root: FilesRootRef;
  target: FileViewerTarget | null;
  /** Selects and scrolls the tree to the open file. */
  onRevealInTree?: (path: string) => void;
  /** Reveals one folder of the open file's path in the tree (a breadcrumb). */
  onRevealFolder?: (path: string) => void;
  /** Leads the header: the Back and Forward buttons of a surface with file history. */
  history?: ReactNode;
  /** Refetches the tree listings (the "File not found" recovery). */
  onRefreshTree?: () => void;
  /** Opens another file of the same root, such as a relative link in a Markdown preview. */
  onOpenFile?: (path: string) => void;
}

const FilePdfView = lazy(() =>
  import("./file-pdf-view").then(module => ({ default: module.FilePdfView }))
);

function basename(path: string): string {
  return path.slice(path.lastIndexOf("/") + 1) || path;
}

/** An SVG's markup, decoded from the image payload for its Source view; `null` if undecodable. */
function svgSource(content: FileContentResponse): string | null {
  if (!content.image_base64 || content.image_mime !== "image/svg+xml") return null;
  try {
    const binary = atob(content.image_base64);
    const bytes = Uint8Array.from(binary, char => char.charCodeAt(0));
    return new TextDecoder("utf-8", { fatal: true }).decode(bytes);
  } catch {
    return null;
  }
}

function TruncationNotice({ size, exits }: { size: number; exits: ReactNode }) {
  const locale = useLocale();

  return (
    <div className="flex flex-wrap items-center gap-x-3 gap-y-1 border-b border-line-soft px-3 py-1">
      <p
        role="status"
        data-testid="file-viewer-truncated"
        className="flex min-w-0 grow items-center gap-2 py-0.5 text-xs text-muted-foreground"
      >
        <Info aria-hidden className="size-3.5 shrink-0" />
        {m.files_showing_the_first({}, { locale })} {formatFileSize(FILE_TEXT_LIMIT, locale)}{" "}
        {m.files_of({}, { locale })} {formatFileSize(size, locale)}
      </p>
      <div className="flex shrink-0 items-center gap-1">{exits}</div>
    </div>
  );
}

/** The latest refresh failed but the file may still exist: the text shown is the last good read. */
function StaleNotice() {
  const locale = useLocale();

  return (
    <p
      role="status"
      data-testid="file-viewer-stale"
      className="flex items-center gap-2 border-b border-line-soft px-3 py-1.5 text-xs text-muted-foreground"
    >
      <Info aria-hidden className="size-3.5 shrink-0" />
      {m.files_couldnt_refresh_this_file_showing_the_last_loaded({}, { locale })}
    </p>
  );
}

/**
 * One open file: its content query, the sensitive gate, and the state to show. Keyed by the
 * target's nonce, so a reopened file starts gated again and old content never mixes with new.
 */
function OpenFileView({
  root,
  path,
  line,
  column,
  findSeed,
  onRevealInTree,
  onRevealFolder,
  history,
  onRefreshTree,
  onOpenFile,
}: {
  root: FilesRootRef;
  path: string;
  line?: number;
  column?: number;
  findSeed?: ViewerFindSeed;
} & Omit<FileViewerPaneProps, "root" | "target">) {
  const locale = useLocale();

  const [revealed, setRevealed] = useState(false);
  const [refreshes, setRefreshes] = useState(0);
  const gated = useQuery(fileContentOptions(root, path, false));
  const reveal = useQuery({ ...fileContentOptions(root, path, true), enabled: revealed });
  const active = revealed ? reveal : gated;
  const state: FileViewerState = fileViewerState(active);
  const stale = fileViewerStale(active);
  const content = "content" in state ? state.content : undefined;
  const refresh = async () => {
    const result = await active.refetch();
    if (result.isSuccess) setRefreshes(count => count + 1);
  };
  // The raw-bytes route never serves a sensitive file, so it has no Download.
  const downloadable = content !== undefined && !content.sensitive;
  const header = (controls: FileViewerControls = {}) => (
    <FileViewerHeader
      root={root}
      path={path}
      history={history}
      size={content?.size}
      refreshing={active.isFetching && !active.isPending}
      onCopyPath={() => copyFilePath(path)}
      onRevealFolder={onRevealFolder}
      onRevealInTree={onRevealInTree ? () => onRevealInTree(path) : undefined}
      onRefresh={() => void refresh()}
      openIn={
        <OpenInButton
          root={root}
          path={path}
          line={controls.line ?? line}
          selectedLine={controls.line ?? line}
        />
      }
      controls={{ ...controls, line: controls.line ?? line }}
    />
  );
  const media = mediaPreviewKind(path);
  const previewKind = textPreviewKind(path);
  const svg = state.kind === "image" && previewKind === "svg" ? svgSource(state.content) : null;
  const text = state.kind === "text" && media === null ? state.text : svg;

  if (text !== null && content) {
    const truncated = content.truncated;
    return (
      <FileTextView
        root={root}
        path={path}
        text={text}
        content={content}
        refreshes={refreshes}
        previewKind={truncated ? null : previewKind}
        line={line}
        column={column}
        findSeed={findSeed}
        header={header}
        notices={
          <>
            {stale ? <StaleNotice /> : null}
            {truncated ? (
              <TruncationNotice
                size={content.size}
                exits={downloadable ? <FileExitActions root={root} path={path} quiet /> : null}
              />
            ) : null}
          </>
        }
        onOpenFile={onOpenFile}
      />
    );
  }

  return (
    <div className="flex h-full min-h-0 flex-col">
      {header()}
      <div className="flex min-h-0 flex-1 flex-col overflow-auto">
        {stateBody(
          state,
          {
            root,
            line,
            path,
            version: active.dataUpdatedAt,
            revealing: revealed && reveal.isPending,
            onReveal: () => setRevealed(true),
            onRetry: () => void active.refetch(),
            onRefreshTree,
            onRevealFolder,
          },
          locale
        )}
      </div>
    </div>
  );
}

/**
 * Video, audio and PDF stream from the raw-bytes route whatever the daemon classified them as
 * (an all-ASCII PDF reads as text); the binary state stays the fallback when playback fails.
 */
function mediaBody(
  content: FileContentResponse,
  props: { root: FilesRootRef; path: string; version: number },
  locale: Locale
) {
  const kind = mediaPreviewKind(props.path);
  if (kind === null) return null;
  const url = rawFileUrl(props.root, props.path, props.version);
  const fallback = (
    <FileViewerBinaryState
      name={basename(props.path)}
      size={content.size}
      action={<FileExitActions root={props.root} path={props.path} />}
    />
  );
  if (kind === "pdf") {
    return (
      <Suspense fallback={<FileViewerLoadingState />}>
        <FilePdfView url={url} title={basename(props.path)} fallback={fallback} />
      </Suspense>
    );
  }
  return (
    <FileMediaPreview
      kind={kind}
      src={url}
      title={basename(props.path)}
      meta={formatFileSize(content.size, locale)}
      fallback={fallback}
      data-testid={`file-viewer-${kind}`}
    />
  );
}

function stateBody(
  state: FileViewerState,
  props: {
    root: FilesRootRef;
    line?: number;
    path: string;
    /** When the content was last read; Refresh changes it, so raw-byte views load again. */
    version: number;
    revealing: boolean;
    onReveal: () => void;
    onRetry: () => void;
    onRefreshTree?: () => void;
    onRevealFolder?: (path: string) => void;
  },
  locale: Locale
) {
  const exits = <FileExitActions root={props.root} path={props.path} />;
  const name = basename(props.path);
  switch (state.kind) {
    case "loading":
      return <FileViewerLoadingState />;
    case "not_found":
      return (
        <FileViewerNotFoundState
          path={props.path}
          onRefreshTree={props.onRefreshTree}
          onRevealFolder={props.onRevealFolder}
        />
      );
    case "outside":
      return (
        <FileViewerOutsideState
          path={props.path}
          openIn={<OpenInButton root={props.root} path={props.path} line={props.line} />}
        />
      );
    case "denied":
      return (
        <FileViewerMessageState
          testId="file-viewer-denied"
          title={m.files_this_file_cant_be_shown({}, { locale })}
          description={m.files_it_resolves_into_a_protected_location({}, { locale })}
        />
      );
    case "not_a_file":
      return (
        <FileViewerMessageState
          testId="file-viewer-not-a-file"
          title={m.files_not_a_file({}, { locale })}
        />
      );
    case "error":
      return (
        <FileViewerMessageState
          testId="file-viewer-error"
          title={m.files_couldnt_read_this_file({}, { locale })}
          description={state.message}
          onRetry={props.onRetry}
        />
      );
    case "image":
      return (
        <FileImagePreview
          data={state.content.image_base64 ?? ""}
          mimeType={state.content.image_mime ?? ""}
          alt={basename(props.path)}
          meta={formatFileSize(state.content.size, locale)}
          fallback={<FileViewerBinaryState name={name} size={state.content.size} action={exits} />}
          data-testid="file-viewer-image"
        />
      );
    case "image_too_large":
      // Past the inline cap the image streams from the raw-bytes route instead.
      return (
        <FileImagePreview
          src={rawFileUrl(props.root, props.path, props.version)}
          alt={basename(props.path)}
          meta={formatFileSize(state.content.size, locale)}
          fallback={
            <FileViewerImageTooLargeState name={name} size={state.content.size} action={exits} />
          }
          data-testid="file-viewer-image"
        />
      );
    case "sensitive":
      return (
        <FileViewerSensitiveState
          size={state.content.size}
          revealing={props.revealing}
          onReveal={props.onReveal}
        />
      );
    case "binary":
      return (
        mediaBody(state.content, props, locale) ?? (
          <FileViewerBinaryState name={name} size={state.content.size} action={exits} />
        )
      );
    case "text":
      return mediaBody(state.content, props, locale);
  }
}

/** The explorer's right pane: every viewer state for the current target. */
export function FileViewerPane({
  root,
  target,
  onRevealInTree,
  onRevealFolder,
  history,
  onRefreshTree,
  onOpenFile,
}: FileViewerPaneProps) {
  if (!target || target.kind === "directory") return <FileViewerSelectState />;
  if (target.kind === "outside") {
    return (
      <FileViewerOutsideState
        path={target.path}
        openIn={<OpenInButton root={root} path={target.path} />}
      />
    );
  }
  return (
    <OpenFileView
      key={`${target.path}#${target.nonce}`}
      root={root}
      path={target.path}
      line={target.line}
      column={target.column}
      findSeed={target.find}
      onRevealInTree={onRevealInTree}
      onRevealFolder={onRevealFolder}
      history={history}
      onRefreshTree={onRefreshTree}
      onOpenFile={onOpenFile}
    />
  );
}
