import * as m from "@compozy/i18n/messages/files";
import { useLocale } from "@compozy/i18n/react";
import type { ReactNode } from "react";

import { Button, Empty, FileTypeIcon, SkeletonText } from "@compozy/ui";
import {
  AlertCircle,
  Ban,
  File,
  FileX,
  FolderTree,
  FolderX,
  Lock,
  RefreshCw,
  type LucideIcon,
} from "@compozy/ui/icons";

import { formatFileSize } from "@/lib/format-file-size";

/** Every state of the viewer pane has one text scale; the narrow tree panel takes the compact one. */
const STATE_INSET = "px-6";

export function FileViewerSelectState() {
  const locale = useLocale();

  return (
    <Empty
      icon={File}
      title={m.files_select_a_file({}, { locale })}
      description={m.files_pick_a_file_in_the_tree_to_read({}, { locale })}
      className={STATE_INSET}
      data-testid="file-viewer-empty"
    />
  );
}

export function FileViewerLoadingState() {
  return (
    <div className="flex flex-col gap-2 p-4" data-testid="file-viewer-loading" aria-busy>
      <SkeletonText lines={8} />
    </div>
  );
}

export function FileViewerOutsideState({ path, openIn }: { path: string; openIn?: ReactNode }) {
  const locale = useLocale();

  return (
    <Empty
      icon={Ban}
      title={m.files_outside_this_project({}, { locale })}
      description={
        <bdi dir="ltr" className="break-all">
          {path}
        </bdi>
      }
      action={openIn}
      className={STATE_INSET}
      data-testid="file-viewer-outside"
    />
  );
}

/**
 * A file that the viewer cannot show: its name, the reason, and what still helps.
 * `icon` names a problem. Without it the state shows the icon of the file type.
 */
function UnshownFileState({
  icon,
  name,
  reason,
  detail,
  action,
  testId,
}: {
  icon?: LucideIcon;
  name: string;
  reason: string;
  detail: ReactNode;
  action?: ReactNode;
  testId: string;
}) {
  return (
    <Empty
      icon={icon ?? <FileTypeIcon path={name} className="size-5" />}
      titleAs="p"
      title={<bdi dir="ltr">{name}</bdi>}
      description={
        <>
          <span>{reason}</span>
          {" · "}
          {detail}
        </>
      }
      action={action}
      className={STATE_INSET}
      data-testid={testId}
    />
  );
}

export function FileViewerNotFoundState({
  path,
  onRefreshTree,
  onRevealFolder,
}: {
  path: string;
  onRefreshTree?: () => void;
  onRevealFolder?: (path: string) => void;
}) {
  const locale = useLocale();
  const slash = path.lastIndexOf("/");
  const folder = slash > 0 ? path.slice(0, slash) : null;

  return (
    <UnshownFileState
      icon={FileX}
      name={path.slice(slash + 1)}
      reason={m.files_file_not_found({}, { locale })}
      detail={
        <bdi dir="ltr" className="break-all">
          {path}
        </bdi>
      }
      action={
        <>
          {onRefreshTree ? (
            <Button type="button" variant="outline" size="sm" onClick={onRefreshTree}>
              <RefreshCw aria-hidden />
              {m.files_refresh_tree({}, { locale })}
            </Button>
          ) : null}
          {folder && onRevealFolder ? (
            <Button
              type="button"
              variant="outline"
              size="sm"
              onClick={() => onRevealFolder(folder)}
            >
              <FolderTree aria-hidden />
              {m.files_show_its_folder({}, { locale })}
            </Button>
          ) : null}
        </>
      }
      testId="file-viewer-not-found"
    />
  );
}

export function FileViewerMessageState({
  title,
  description,
  testId,
  compact = false,
  onRetry,
}: {
  title: string;
  description?: ReactNode;
  testId: string;
  /** For the tree panel. */
  compact?: boolean;
  onRetry?: () => void;
}) {
  const locale = useLocale();

  return (
    <Empty
      size={compact ? "compact" : "default"}
      icon={AlertCircle}
      title={title}
      description={description}
      action={
        onRetry ? (
          <Button type="button" variant="outline" size="sm" onClick={onRetry}>
            {m.files_try_again({}, { locale })}
          </Button>
        ) : undefined
      }
      className={compact ? "px-3" : STATE_INSET}
      data-testid={testId}
    />
  );
}

interface UnshownFileProps {
  name: string;
  size: number;
  /** The ways out (`FileExitActions`). */
  action?: ReactNode;
}

export function FileViewerBinaryState({ name, size, action }: UnshownFileProps) {
  const locale = useLocale();

  return (
    <UnshownFileState
      name={name}
      reason={m.files_binary_file({}, { locale })}
      detail={m.files_count_no_preview({ count: formatFileSize(size, locale) }, { locale })}
      action={action}
      testId="file-viewer-binary"
    />
  );
}

export function FileViewerImageTooLargeState({ name, size, action }: UnshownFileProps) {
  const locale = useLocale();

  return (
    <UnshownFileState
      name={name}
      reason={m.files_image_too_large_to_preview({}, { locale })}
      detail={formatFileSize(size, locale)}
      action={action}
      testId="file-viewer-image-too-large"
    />
  );
}

export function FileViewerSensitiveState({
  size,
  revealing,
  onReveal,
}: {
  size: number;
  revealing: boolean;
  onReveal: () => void;
}) {
  const locale = useLocale();

  return (
    <Empty
      icon={Lock}
      title={m.files_sensitive_file({}, { locale })}
      description={m.files_count_its_contents_stay_hidden_until_you_show(
        { count: formatFileSize(size, locale) },
        { locale }
      )}
      action={
        <Button type="button" size="sm" disabled={revealing} onClick={onReveal}>
          {m.files_show_contents({}, { locale })}
        </Button>
      }
      className={STATE_INSET}
      data-testid="file-viewer-sensitive"
    />
  );
}

export function FileTreeUnavailableState({
  action,
  compact = false,
}: {
  action?: ReactNode;
  /** For the tree panel. */
  compact?: boolean;
}) {
  const locale = useLocale();

  return (
    <Empty
      size={compact ? "compact" : "default"}
      icon={FolderX}
      title={m.files_this_worktree_is_no_longer_on_disk({}, { locale })}
      description={m.files_its_directory_was_removed_so_there_are_no({}, { locale })}
      action={action}
      className={compact ? "px-3" : STATE_INSET}
      data-testid="files-root-unavailable"
    />
  );
}
