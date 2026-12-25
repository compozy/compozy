import * as m from "@compozy/i18n/messages/session_sidebar";
import { useLocale } from "@compozy/i18n/react";
import { Info, RefreshCw, WifiOff, X } from "@compozy/ui/icons";
import type { ReactNode } from "react";

import { Alert, Button, cn } from "@compozy/ui";

import type { ComputerFixture } from "@/systems/computers/mocks/remote-computers-types";

function RailNotice({
  icon,
  title,
  body,
  action,
  testId,
}: {
  icon: ReactNode;
  title: string;
  body: string;
  action?: ReactNode;
  testId?: string;
}) {
  return (
    <Alert
      className="mx-2.5 mb-2 flex w-auto items-start gap-2.5 rounded-md border-line bg-surface-2/60 px-3 py-2.5"
      data-testid={testId}
      role="status"
      variant="neutral"
    >
      {icon}
      <div className="flex min-w-0 flex-1 flex-col gap-1">
        <p className="m-0 text-small-body text-fg">{title}</p>
        <p className="m-0 text-eyebrow text-muted-foreground">{body}</p>
      </div>
      {action}
    </Alert>
  );
}

/** A scope on an offline computer: its last known rows stay, dimmed, under one way back (`S8`). */
export function SessionListOfflineNotice({
  computer,
  onReconnect,
  reconnecting = false,
  testIdPrefix = "session-list",
}: {
  computer: Pick<ComputerFixture, "id" | "name" | "lastConnectedLabel">;
  onReconnect?: () => void;
  reconnecting?: boolean;
  testIdPrefix?: string;
}) {
  const locale = useLocale();

  return (
    <RailNotice
      action={
        onReconnect ? (
          <Button
            className="h-6 shrink-0 px-2 text-badge"
            disabled={reconnecting}
            onClick={onReconnect}
            size="xs"
            type="button"
            variant="secondary"
          >
            <RefreshCw
              aria-hidden="true"
              className={cn("size-3", reconnecting && "app-motion-safe:animate-spin")}
            />
            {m.session_sidebar_reconnect({}, { locale })}
          </Button>
        ) : undefined
      }
      body={m.session_sidebar_last_seen_value_these_sessions_continue_when_it(
        { value: computer.lastConnectedLabel || m.session_sidebar_never({}, { locale }) },
        { locale }
      )}
      icon={<WifiOff aria-hidden="true" className="shrink-0" />}
      testId={`${testIdPrefix}-offline-notice`}
      title={m.session_sidebar_name_is_offline({ name: computer.name }, { locale })}
    />
  );
}

/** The scoped computer left the account or was disabled: falls back to all computers (`C2`, `C4`). */
export function SessionListScopeRemovedNotice({
  name,
  onDismiss,
  testIdPrefix = "session-list",
}: {
  name: string;
  onDismiss?: () => void;
  testIdPrefix?: string;
}) {
  const locale = useLocale();

  return (
    <RailNotice
      action={
        onDismiss ? (
          <Button
            aria-label={m.session_sidebar_dismiss_notice({}, { locale })}
            className="size-6 shrink-0 text-subtle"
            onClick={onDismiss}
            size="icon-xs"
            type="button"
            variant="quiet"
          >
            <X aria-hidden="true" className="size-3" />
          </Button>
        ) : undefined
      }
      body={m.session_sidebar_this_window_shows_every_computer_now({}, { locale })}
      icon={<Info aria-hidden="true" className="shrink-0" />}
      testId={`${testIdPrefix}-scope-removed-notice`}
      title={m.session_sidebar_name_was_removed({ name }, { locale })}
    />
  );
}
