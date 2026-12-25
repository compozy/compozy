import * as m from "@compozy/i18n/messages/files";
import { useLocale } from "@compozy/i18n/react";
import { use, type ReactNode } from "react";

import {
  Button,
  CodeViewer,
  FileImagePreview,
  ResizableHandle,
  ResizablePanel,
  ResizablePanelGroup,
} from "@compozy/ui";
import { MessageSquarePlus } from "@compozy/ui/icons";

import type { FileContentResponse, FilesRootRef } from "../adapters/files-api";
import { FilesAddToChatContext } from "../contexts/files-add-to-chat-context";
import { useFileTextView } from "../hooks/use-file-text-view";
import type { TextPreviewKind } from "../lib/file-preview";
import { sourceLines } from "../lib/file-reference";
import type { ViewerFindSeed } from "../lib/file-viewer-target";
import { FileTextPreview } from "./file-text-preview";
import type { FileViewerControls } from "./file-viewer-header";
import { ViewerFindBar } from "./viewer-find-bar";
import { ViewerLineBar } from "./viewer-line-bar";

export interface FileTextViewProps {
  root: FilesRootRef;
  path: string;
  /** The source shown in Source mode and searched by Find. */
  text: string;
  content: FileContentResponse;
  /** Counts the reader's refreshes, so a live preview loads again with its other files. */
  refreshes?: number;
  /** The file's rendered form; `null` when it has none or it is truncated (Source only). */
  previewKind: TextPreviewKind | null;
  line?: number;
  column?: number;
  findSeed?: ViewerFindSeed;
  /** Builds the header around this view's controls (mode, wrap, Go to line). */
  header: (controls: FileViewerControls) => ReactNode;
  /** Notices under the header (stale, truncated); Find and Go to line follow them in Source. */
  notices: ReactNode;
  onOpenFile?: (path: string) => void;
}

function basename(path: string): string {
  return path.slice(path.lastIndexOf("/") + 1) || path;
}

function PreviewBody({
  kind,
  root,
  path,
  text,
  content,
  refreshes,
  onOpenFile,
}: {
  kind: TextPreviewKind;
  root: FilesRootRef;
  path: string;
  text: string;
  content: FileContentResponse;
  refreshes: number;
  onOpenFile?: (path: string) => void;
}) {
  if (kind === "svg") {
    return (
      <FileImagePreview
        data={content.image_base64 ?? ""}
        mimeType="image/svg+xml"
        alt={basename(path)}
        data-testid="file-viewer-image"
      />
    );
  }
  return (
    <FileTextPreview
      kind={kind}
      root={root}
      path={path}
      text={text}
      version={content.revision ?? `${content.size}`}
      refreshes={refreshes}
      onOpenFile={onOpenFile}
    />
  );
}

/**
 * An open text file (or SVG): Source in the virtualized code viewer, Preview in the format's
 * renderer, or both side by side. A file opened at a line or a Find seed starts in Source so the
 * target stays visible; picking a mode remembers it for the file's kind.
 */
export function FileTextView({
  root,
  path,
  text,
  content,
  refreshes = 0,
  previewKind,
  line,
  column,
  findSeed,
  header,
  notices,
  onOpenFile,
}: FileTextViewProps) {
  const locale = useLocale();

  const addToChat = use(FilesAddToChatContext);
  const view = useFileTextView({ text, previewKind, line, column, findSeed });
  const { mode, wrap, find, lineBar, viewerRef, onKeyDown } = view;
  const shown = { line: view.line, column: view.column };
  // A diagnostic points at a single source column until the reader starts a search.
  const location =
    !find.open && shown.line && shown.column
      ? [{ line: shown.line, start: shown.column - 1, end: shown.column }]
      : null;
  const bar = find.open ? (
    <ViewerFindBar find={find} truncated={content.truncated} onClose={view.closeFind} />
  ) : lineBar !== null ? (
    <ViewerLineBar focusToken={lineBar} onGo={view.goToLine} onClose={view.closeLineBar} />
  ) : null;
  const viewerHeader = header({
    ...(previewKind ? { mode, onModeChange: view.chooseMode } : {}),
    // Wrap applies to the source, so a rendered-only view does not offer it.
    ...(mode === "preview" ? {} : { wrap, onWrapChange: view.setWrap }),
    onGoToLine: view.openLineBar,
    line: shown.line,
  });
  const source = (withHeader: boolean) => (
    <CodeViewer
      path={path}
      text={text}
      targetLine={shown.line ?? null}
      targetKey={view.targetKey}
      wrap={wrap}
      cacheKey={content.revision ?? `${content.size}`}
      header={withHeader ? viewerHeader : undefined}
      notice={
        <>
          {withHeader ? notices : null}
          {bar}
        </>
      }
      findMatches={location ?? find.matches}
      activeFindMatch={location ? 0 : find.active}
      pastEndNotice={(requested, last) =>
        m.files_line_value_is_past_the_end_value2_lines(
          { value: requested.toLocaleString(locale), value2: last.toLocaleString(locale) },
          { locale }
        )
      }
      selectionAction={
        addToChat
          ? ({ startLine: start, endLine: end }, dismiss) => (
              <Button
                type="button"
                variant="quiet"
                size="xs"
                data-testid="file-viewer-add-selection-to-chat"
                // Keep the selection: a press would collapse it before the click lands.
                onMouseDown={event => event.preventDefault()}
                onClick={() => {
                  const lines = { start, end, text: sourceLines(text, start, end) };
                  addToChat({ root, path, lines });
                  dismiss();
                }}
              >
                <MessageSquarePlus aria-hidden data-icon="inline-start" />
                {m.files_add_to_chat({}, { locale })}
              </Button>
            )
          : undefined
      }
      data-testid="file-viewer-text"
    />
  );
  const preview = previewKind ? (
    <div className="flex h-full min-h-0 flex-col" data-testid="file-viewer-preview">
      <PreviewBody
        kind={previewKind}
        root={root}
        path={path}
        text={text}
        content={content}
        refreshes={refreshes}
        onOpenFile={onOpenFile}
      />
    </div>
  ) : null;
  return (
    // The viewer is a labelled region that takes focus programmatically and owns its
    // shortcuts (Cmd/Ctrl+F, Ctrl+G, Alt+Z, Cmd/Ctrl+Shift+V, Escape); it is not itself a control.
    <div
      ref={viewerRef}
      role="region"
      aria-label={m.files_contents_of_path({ path }, { locale })}
      tabIndex={-1}
      onKeyDown={onKeyDown}
      className="flex h-full min-h-0 flex-col outline-none"
      data-testid="file-viewer-focus"
      data-mode={mode}
    >
      {mode === "source" ? (
        source(true)
      ) : (
        <>
          {viewerHeader}
          {notices}
          {mode === "preview" ? (
            <div className="flex min-h-0 flex-1 flex-col">{preview}</div>
          ) : (
            <ResizablePanelGroup
              orientation="horizontal"
              className="min-h-0 flex-1"
              data-testid="file-viewer-split"
            >
              <ResizablePanel minSize={200} style={{ overflow: "hidden" }}>
                {source(false)}
              </ResizablePanel>
              <ResizableHandle aria-label={m.files_resize_source_and_preview({}, { locale })} />
              <ResizablePanel minSize={200} style={{ overflow: "hidden" }}>
                {preview}
              </ResizablePanel>
            </ResizablePanelGroup>
          )}
        </>
      )}
    </div>
  );
}
