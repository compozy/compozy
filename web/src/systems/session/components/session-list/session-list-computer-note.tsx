import * as m from "@compozy/i18n/messages/session_sidebar";
import { useLocale } from "@compozy/i18n/react";
import { Sparkles, TriangleAlert, WifiOff, type LucideIcon } from "@compozy/ui/icons";
import type { ReactNode } from "react";

import { Button, Icon } from "@compozy/ui";

import {
  ScopedComputerError,
  ScopedComputerSkeleton,
  type ComputerRead,
} from "@/systems/computers";

import { GroupNote } from "./session-list-group-note";

const SMALL_ACTION_CLASS = "h-6 shrink-0 px-2 text-badge";

export interface SessionListComputerNoteProps {
  icon?: LucideIcon;
  tone?: "subtle" | "warning";
  action?: ReactNode;
  children: ReactNode;
  testId?: string;
}

/** Inline computer status or refusal note inside a computer section (`F7`). */
export function SessionListComputerNote({
  icon,
  tone = "subtle",
  action,
  children,
  testId,
}: SessionListComputerNoteProps) {
  return (
    <GroupNote>
      <span className="flex min-w-0 flex-1 items-center gap-1.5" data-testid={testId}>
        {icon ? (
          <Icon
            as={icon}
            className={tone === "warning" ? "shrink-0 text-warning" : "shrink-0 text-faint"}
            size="sm"
          />
        ) : null}
        <span className="min-w-0 flex-1 leading-snug text-pretty wrap-anywhere rtl:text-right rtl:[unicode-bidi:plaintext]">
          {children}
        </span>
        {action}
      </span>
    </GroupNote>
  );
}

export interface SessionListComputerStateNoticeProps {
  computerId: string;
  name: string;
  read: ComputerRead;
  onRetry: () => void;
  onUpgrade?: () => void;
  onOpenDetails?: () => void;
  testIdPrefix: string;
}

/**
 * Non-row state bodies for a computer section (`S1`–`S6`):
 * connecting skeleton, failed with Retry, offline with no cached rows, Needs Pro with Upgrade,
 * or incompatible with Details. Returns `null` when the computer holds a live/cached row body.
 */
export function SessionListComputerStateNotice({
  computerId,
  name,
  read,
  onRetry,
  onUpgrade,
  onOpenDetails,
  testIdPrefix,
}: SessionListComputerStateNoticeProps) {
  const locale = useLocale();

  switch (read) {
    case "connecting":
      return (
        <ScopedComputerSkeleton className="mx-1" computerId={computerId} computerName={name} />
      );
    case "failed":
      return (
        <ScopedComputerError
          className="mx-1"
          computerId={computerId}
          computerName={name}
          onRetry={onRetry}
        />
      );
    case "denied":
      return (
        <ScopedComputerError
          className="mx-1"
          computerId={computerId}
          computerName={name}
          denied
          onRetry={onRetry}
        />
      );
    case "offline_empty":
      return (
        <SessionListComputerNote
          icon={WifiOff}
          testId={`${testIdPrefix}-computer-${computerId}-offline-empty`}
        >
          {name} {m.session_sidebar_is_offline_its_sessions_show_when_it_reconnects({}, { locale })}
        </SessionListComputerNote>
      );
    case "needs_pro":
      return (
        <SessionListComputerNote
          action={
            onUpgrade ? (
              <Button
                className={SMALL_ACTION_CLASS}
                onClick={onUpgrade}
                size="xs"
                type="button"
                variant="secondary"
              >
                {m.session_sidebar_upgrade({}, { locale })}
              </Button>
            ) : undefined
          }
          icon={Sparkles}
          testId={`${testIdPrefix}-computer-${computerId}-needs-pro`}
        >
          {m.session_sidebar_pro_lists_sessions_from_more_than_one_remote({}, { locale })}
        </SessionListComputerNote>
      );
    case "incompatible":
      return (
        <SessionListComputerNote
          action={
            onOpenDetails ? (
              <Button
                className={SMALL_ACTION_CLASS}
                onClick={onOpenDetails}
                size="xs"
                type="button"
                variant="secondary"
              >
                {m.session_sidebar_details({}, { locale })}
              </Button>
            ) : undefined
          }
          icon={TriangleAlert}
          testId={`${testIdPrefix}-computer-${computerId}-incompatible`}
          tone="warning"
        >
          {m.session_sidebar_update_compozy_os_on({}, { locale })} {name}{" "}
          {m.session_sidebar_to_list_its_sessions({}, { locale })}
        </SessionListComputerNote>
      );
    default:
      return null;
  }
}
