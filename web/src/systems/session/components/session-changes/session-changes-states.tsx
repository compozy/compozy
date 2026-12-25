import * as m from "@compozy/i18n/messages/session_work";
import { useLocale } from "@compozy/i18n/react";
import type { ReactNode } from "react";

import {
  Alert,
  AlertDescription,
  Button,
  Empty,
  SkeletonText,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@compozy/ui";
import {
  AlertCircle,
  ChevronLeft,
  ChevronRight,
  FileDiff,
  FolderX,
  GitBranch,
  Layers,
} from "@compozy/ui/icons";

import { formatChangeCount } from "../../lib/session-changes";

/** A toolbar or header icon button with its label as tooltip and accessible name. */
export function ChangesIconAction({
  label,
  onClick,
  pressed,
  disabled,
  testId,
  children,
}: {
  label: string;
  onClick: () => void;
  pressed?: boolean;
  disabled?: boolean;
  testId: string;
  children: ReactNode;
}) {
  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <Button
            type="button"
            variant="quiet"
            size="icon-xs"
            aria-label={label}
            aria-pressed={pressed}
            disabled={disabled}
            data-testid={testId}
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

/** Loading summary: a skeleton header and three file skeletons (`_uiux.md` S2). */
export function ChangesLoadingState() {
  return (
    <div className="flex flex-col gap-4 p-3" aria-busy data-testid="changes-loading">
      <SkeletonText lines={1} />
      {[0, 1, 2].map(index => (
        <div key={index} className="flex flex-col gap-2 rounded-md border border-line-soft p-3">
          <SkeletonText lines={4} />
        </div>
      ))}
    </div>
  );
}

export function ChangesMessageState({
  icon,
  title,
  description,
  action,
  testId,
}: {
  icon: typeof FileDiff;
  title: string;
  description?: ReactNode;
  action?: ReactNode;
  testId: string;
}) {
  return (
    <Empty
      size="compact"
      icon={icon}
      title={title}
      description={description}
      action={action}
      data-testid={testId}
    />
  );
}

/** The summary read failed with nothing to keep: one truthful state per daemon code. */
export function ChangesErrorState({
  code,
  message,
  base,
  onPickBase,
  onRetry,
}: {
  code: string | null;
  message: string | null;
  base: string | undefined;
  onPickBase: () => void;
  onRetry: () => void;
}) {
  const locale = useLocale();

  if (code === "not_a_git_repository") {
    return (
      <ChangesMessageState
        icon={FolderX}
        title={m.session_work_this_folder_isnt_a_git_repository({}, { locale })}
        description={m.session_work_changes_need_git_files_still_works({}, { locale })}
        testId="changes-not-a-repo"
      />
    );
  }
  if (code === "base_not_found") {
    return (
      <ChangesMessageState
        icon={GitBranch}
        title={
          base
            ? m.session_work_base_base_not_found({ base }, { locale })
            : m.session_work_base_not_found({}, { locale })
        }
        description={m.session_work_pick_another_base_to_compare_against({}, { locale })}
        action={
          <Button type="button" variant="outline" size="sm" onClick={onPickBase}>
            {m.session_work_choose_base({}, { locale })}
          </Button>
        }
        testId="changes-base-not-found"
      />
    );
  }
  return (
    <ChangesMessageState
      icon={AlertCircle}
      title={m.session_work_couldnt_read_changes({}, { locale })}
      description={message ?? undefined}
      action={
        <Button type="button" variant="outline" size="sm" onClick={onRetry}>
          {m.session_work_retry({}, { locale })}
        </Button>
      }
      testId="changes-error"
    />
  );
}

/** A refresh failed: the last good summary stays below (US-010.EC-2). */
export function ChangesRefreshFailed({ onRetry }: { onRetry: () => void }) {
  const locale = useLocale();

  return (
    <Alert variant="warning" className="rounded-none border-x-0 border-t-0 py-1.5" role="status">
      <AlertCircle aria-hidden />
      <AlertDescription
        className="flex flex-wrap items-center gap-x-2 gap-y-1"
        data-testid="changes-refresh-failed"
      >
        {m.session_work_couldnt_refresh({}, { locale })}
        <span aria-hidden className="text-faint">
          ·
        </span>
        <Button type="button" variant="link" size="xs" className="h-auto px-0" onClick={onRetry}>
          {m.session_work_retry({}, { locale })}
        </Button>
      </AlertDescription>
    </Alert>
  );
}

/** The chosen base is gone; Changes compares against the default base (US-008.EC-1). */
export function ChangesBaseFallbackNote({ base }: { base: string }) {
  const locale = useLocale();

  return (
    <Alert variant="warning" className="rounded-none border-x-0 border-t-0 py-1.5" role="status">
      <GitBranch aria-hidden />
      <AlertDescription data-testid="changes-base-fallback">
        {m.session_work_base({}, { locale })} {base}{" "}
        {m.session_work_no_longer_exists_showing_changes_against_the_default({}, { locale })}
      </AlertDescription>
    </Alert>
  );
}

/** Large mode: one file at a time with steppers (US-009.AC-1, EC-2). */
export function ChangesLargeBanner({
  index,
  count,
  onStep,
}: {
  index: number;
  count: number;
  onStep: (delta: -1 | 1) => void;
}) {
  const locale = useLocale();

  return (
    <Alert variant="info" className="rounded-none border-x-0 border-t-0 py-1.5" role="status">
      <Layers aria-hidden />
      <AlertDescription className="flex items-center gap-2" data-testid="changes-large-banner">
        <span className="min-w-0 flex-1 truncate text-fg">
          {m.session_work_this_diff_is_large_showing_one_file_at({}, { locale })}
        </span>
        <span className="shrink-0 tabular-nums" data-testid="changes-large-position">
          {formatChangeCount(index + 1, undefined, locale)} {m.session_work_of({}, { locale })}{" "}
          {formatChangeCount(count, undefined, locale)}
        </span>
        <ChangesIconAction
          label={m.session_work_previous_file({}, { locale })}
          testId="changes-previous-file"
          disabled={index <= 0}
          onClick={() => onStep(-1)}
        >
          <ChevronLeft aria-hidden className="size-3.5" />
        </ChangesIconAction>
        <ChangesIconAction
          label={m.session_work_next_file({}, { locale })}
          testId="changes-next-file"
          disabled={index >= count - 1}
          onClick={() => onStep(1)}
        >
          <ChevronRight aria-hidden className="size-3.5" />
        </ChangesIconAction>
      </AlertDescription>
    </Alert>
  );
}

/** More than 3,000 changed files: the list stops, the totals don't (US-009.EC-1). */
export function ChangesTruncatedNote({ shown, total }: { shown: number; total: number }) {
  const locale = useLocale();

  return (
    <p
      className="shrink-0 border-b border-line-soft px-3 py-1.5 text-xs text-muted-foreground"
      data-testid="changes-truncated"
    >
      {m.session_work_showing({}, { locale })} {formatChangeCount(shown, undefined, locale)}{" "}
      {m.session_work_of({}, { locale })} {formatChangeCount(total, undefined, locale)}{" "}
      {m.session_work_files({}, { locale })}
    </p>
  );
}
