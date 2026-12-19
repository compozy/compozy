import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/files";
import { useLocale } from "@compozy/i18n/react";
import type { ReactNode } from "react";

import {
  Button,
  ToggleGroup,
  ToggleGroupItem,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@compozy/ui";
import { Copy, FolderTree, RefreshCw } from "@compozy/ui/icons";

import { cn } from "@/lib/utils";

import type { FileViewerMode } from "../lib/file-preview";
import { formatFileSize } from "../lib/format-file-size";

const modeLabelsForLocale = (locale = getLocale()): Record<FileViewerMode, string> => ({
  source: m.files_source({}, { locale }),
  preview: m.files_preview({}, { locale }),
  split: m.files_split({}, { locale }),
});

/** Source / Preview / Split, for files with a rendered form (Cmd/Ctrl+Shift+V flips the first two). */
function FileViewerModeToggle({
  mode,
  onModeChange,
}: {
  mode: FileViewerMode;
  onModeChange: (mode: FileViewerMode) => void;
}) {
  const locale = useLocale();

  return (
    <ToggleGroup
      size="sm"
      aria-label={m.files_view({}, { locale })}
      value={[mode]}
      onValueChange={value => {
        const next = value[0];
        if (next === "source" || next === "preview" || next === "split") onModeChange(next);
      }}
      data-testid="file-viewer-mode"
    >
      {(Object.keys(modeLabelsForLocale(locale)) as FileViewerMode[]).map(value => (
        <ToggleGroupItem key={value} value={value} data-testid={`file-viewer-mode-${value}`}>
          {modeLabelsForLocale(locale)[value]}
        </ToggleGroupItem>
      ))}
    </ToggleGroup>
  );
}

function HeaderAction({
  label,
  onClick,
  disabled,
  children,
  testId,
}: {
  label: string;
  onClick: () => void;
  disabled?: boolean;
  children: ReactNode;
  testId: string;
}) {
  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <Button
            type="button"
            variant="quiet"
            size="icon-sm"
            aria-label={label}
            data-testid={testId}
            disabled={disabled}
            onClick={onClick}
          />
        }
      >
        {children}
      </TooltipTrigger>
      <TooltipContent>{label}</TooltipContent>
    </Tooltip>
  );
}

export interface FileViewerHeaderProps {
  path: string;
  size?: number;
  refreshing?: boolean;
  onCopyPath: () => void;
  onRevealInTree?: () => void;
  onRefresh: () => void;
  /** The Open in slot (desktop only); absent elsewhere. */
  openIn?: ReactNode;
  /** The view mode, for files with a rendered form; the toggle is absent without it. */
  mode?: FileViewerMode;
  onModeChange?: (mode: FileViewerMode) => void;
}

/** Path (directory muted, basename emphasised), size, and the viewer's header actions. */
export function FileViewerHeader({
  path,
  size,
  refreshing = false,
  onCopyPath,
  onRevealInTree,
  onRefresh,
  openIn,
  mode,
  onModeChange,
}: FileViewerHeaderProps) {
  const locale = useLocale();

  const slash = path.lastIndexOf("/");
  const directory = slash < 0 ? "" : path.slice(0, slash + 1);
  const name = slash < 0 ? path : path.slice(slash + 1);
  return (
    <div
      data-testid="file-viewer-header"
      className="flex min-h-9 min-w-0 shrink-0 flex-wrap items-center gap-x-2 gap-y-1 border-b border-line-soft px-3 py-1"
    >
      <div className="flex min-w-0 grow basis-44 items-center gap-2">
        <p dir="ltr" className="flex min-w-0 flex-1 font-mono text-xs" title={path}>
          <span className="min-w-0 truncate text-muted-foreground">{directory}</span>
          <span className="max-w-full shrink-0 truncate font-medium text-fg">{name}</span>
        </p>
        {size !== undefined ? (
          <span dir="ltr" className="shrink-0 text-xs text-muted-foreground tabular-nums">
            {formatFileSize(size, locale)}
          </span>
        ) : null}
      </div>
      {mode && onModeChange ? (
        <FileViewerModeToggle mode={mode} onModeChange={onModeChange} />
      ) : null}
      <div className="ms-auto flex shrink-0 items-center gap-0.5">
        <HeaderAction
          label={m.files_copy_path({}, { locale })}
          testId="file-viewer-copy-path"
          onClick={onCopyPath}
        >
          <Copy aria-hidden className="size-3.5" />
        </HeaderAction>
        {onRevealInTree ? (
          <HeaderAction
            label={m.files_reveal_in_tree({}, { locale })}
            testId="file-viewer-reveal"
            onClick={onRevealInTree}
          >
            <FolderTree aria-hidden className="size-3.5" />
          </HeaderAction>
        ) : null}
        <HeaderAction
          label={m.files_refresh({}, { locale })}
          testId="file-viewer-refresh"
          disabled={refreshing}
          onClick={onRefresh}
        >
          <RefreshCw
            aria-hidden
            className={cn("size-3.5", refreshing && "app-motion-safe:animate-spin")}
          />
        </HeaderAction>
        {openIn}
      </div>
    </div>
  );
}
