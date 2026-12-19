import * as m from "@compozy/i18n/messages/files";
import { useLocale } from "@compozy/i18n/react";
import type { ReactNode } from "react";

import { Button, Empty, SkeletonText } from "@compozy/ui";
import { AlertCircle, Ban, File, FileX, FolderX, ImageIcon, Lock } from "@compozy/ui/icons";

import { formatFileSize } from "../lib/format-file-size";

export function FileViewerSelectState() {
  const locale = useLocale();

  return (
    <Empty
      size="compact"
      icon={File}
      title={m.files_select_a_file({}, { locale })}
      description={m.files_pick_a_file_in_the_tree_to_read({}, { locale })}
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
      size="compact"
      icon={Ban}
      title={m.files_outside_this_project({}, { locale })}
      description={
        <bdi dir="ltr" className="font-mono break-all">
          {path}
        </bdi>
      }
      action={openIn}
      data-testid="file-viewer-outside"
    />
  );
}

export function FileViewerNotFoundState({
  path,
  onRefreshTree,
}: {
  path: string;
  onRefreshTree?: () => void;
}) {
  const locale = useLocale();

  return (
    <Empty
      size="compact"
      icon={FileX}
      title={m.files_file_not_found({}, { locale })}
      description={
        <bdi dir="ltr" className="font-mono break-all">
          {path}
        </bdi>
      }
      action={
        onRefreshTree ? (
          <Button type="button" variant="outline" size="sm" onClick={onRefreshTree}>
            {m.files_refresh_tree({}, { locale })}
          </Button>
        ) : undefined
      }
      data-testid="file-viewer-not-found"
    />
  );
}

export function FileViewerMessageState({
  title,
  description,
  testId,
  onRetry,
}: {
  title: string;
  description?: ReactNode;
  testId: string;
  onRetry?: () => void;
}) {
  const locale = useLocale();

  return (
    <Empty
      size="compact"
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
      data-testid={testId}
    />
  );
}

export function FileViewerBinaryState({ size }: { size: number }) {
  const locale = useLocale();

  return (
    <Empty
      size="compact"
      icon={File}
      title={m.files_binary_file({}, { locale })}
      description={m.files_count_no_preview({ count: formatFileSize(size, locale) }, { locale })}
      data-testid="file-viewer-binary"
    />
  );
}

export function FileViewerImageTooLargeState({ size }: { size: number }) {
  const locale = useLocale();

  return (
    <Empty
      size="compact"
      icon={ImageIcon}
      title={m.files_image_too_large_to_preview({}, { locale })}
      description={formatFileSize(size, locale)}
      data-testid="file-viewer-image-too-large"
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
      size="compact"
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
      data-testid="file-viewer-sensitive"
    />
  );
}

export function FileTreeUnavailableState({ action }: { action?: ReactNode }) {
  const locale = useLocale();

  return (
    <Empty
      size="compact"
      icon={FolderX}
      title={m.files_this_worktree_is_no_longer_on_disk({}, { locale })}
      description={m.files_its_directory_was_removed_so_there_are_no({}, { locale })}
      action={action}
      data-testid="files-root-unavailable"
    />
  );
}
