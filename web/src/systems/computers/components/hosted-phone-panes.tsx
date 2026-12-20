import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/computers";
import { useLocale } from "@compozy/i18n/react";
import {
  Check,
  ChevronRight,
  CircleCheck,
  MessageSquare,
  RefreshCw,
  ShieldAlert,
  TerminalSquare,
  X,
} from "@compozy/ui/icons";

import { Button, cn, Empty, Pill, Spinner, StatusDot } from "@compozy/ui";

import {
  useSessionTitleOf,
  pendingInteractionReason,
  toSessionBadge,
  type SessionPayload,
} from "@/systems/session";

export interface HostedPhoneApprovalItem {
  id: string;
  requestId: string;
  turnId: string;
  sessionId: string;
  workspaceId: string;
  sessionTitle: string;
  projectName: string;
  title: string;
  command: string;
  kind: "permission" | "clarify";
}

function formatUpdatedAge(iso: string | undefined, locale: Locale = getLocale()): string {
  if (!iso) return "";
  const parsed = Date.parse(iso);
  if (Number.isNaN(parsed)) return "";
  const seconds = Math.max(0, Math.floor((Date.now() - parsed) / 1000));
  if (seconds < 60) return m.computers_now({}, { locale });
  const minutes = Math.floor(seconds / 60);
  if (minutes < 60) return m.computers_minutes_m({ minutes }, { locale });
  const hours = Math.floor(minutes / 60);
  if (hours < 24) return m.computers_hours_h({ hours }, { locale });
  return m.computers_value_d({ value: String(Math.floor(hours / 24)) }, { locale });
}

function sessionStatusTone(
  session: SessionPayload
): "success" | "warning" | "destructive" | "faint" {
  const badge = toSessionBadge(session.badge);
  if (
    badge === "waiting-for-auth" ||
    badge === "waiting-for-input" ||
    badge === "needs-attention"
  ) {
    return "warning";
  }
  if (badge === "failed" || badge === "hung" || badge === "unhealthy") return "destructive";
  if (badge === "running" || session.state === "starting") return "success";
  return "faint";
}

function sessionStatusLabel(session: SessionPayload, locale: Locale = getLocale()): string {
  const badge = toSessionBadge(session.badge);
  if (badge === "waiting-for-auth") return m.computers_needs_approval({}, { locale });
  if (badge === "waiting-for-input") return m.computers_needs_input({}, { locale });
  if (badge === "failed" || badge === "hung" || badge === "unhealthy")
    return m.computers_error({}, { locale });
  if (badge === "running" || session.state === "starting")
    return m.computers_running({}, { locale });
  if (session.state === "stopped" || badge === "stopped")
    return m.computers_stopped({}, { locale });
  return m.computers_idle({}, { locale });
}

export interface HostedPhoneSessionListProps {
  computerName: string;
  sessions: readonly SessionPayload[];
  workspaceNameById: ReadonlyMap<string, string>;
  loading: boolean;
  error: Error | null;
  onRetry: () => void;
  onOpenSession: (session: SessionPayload) => void;
}

/**
 * Compact phone session list (`< 1024px`, U8): single-column list of the hosted
 * computer's sessions with status dot, workspace name, pending reason, and tap-to-open.
 */
export function HostedPhoneSessionList({
  computerName,
  sessions,
  workspaceNameById,
  loading,
  error,
  onRetry,
  onOpenSession,
}: HostedPhoneSessionListProps) {
  const locale = useLocale();

  const titleOf = useSessionTitleOf();
  if (loading && sessions.length === 0) {
    return (
      <div className="flex flex-1 items-center-safe justify-center overflow-y-auto p-6 text-small-body text-muted-foreground">
        <Spinner aria-hidden="true" className="mr-2 size-4" />
        {m.computers_loading_sessions({}, { locale })}
      </div>
    );
  }

  if (error && sessions.length === 0) {
    return (
      <div className="flex flex-1 items-center-safe justify-center overflow-y-auto p-6">
        <Empty
          action={
            <Button onClick={onRetry} size="sm" type="button" variant="secondary">
              <RefreshCw className="size-3.5" />
              {m.computers_retry({}, { locale })}
            </Button>
          }
          description={error.message}
          icon={MessageSquare}
          title={m.computers_couldnt_load_sessions_on_computer_name(
            { computer_name: computerName },
            { locale }
          )}
        />
      </div>
    );
  }

  if (sessions.length === 0) {
    return (
      <div className="flex flex-1 items-center-safe justify-center overflow-y-auto p-6">
        <Empty
          description={m.computers_start_a_session_on_computer_name_and_it(
            { computer_name: computerName },
            { locale }
          )}
          icon={MessageSquare}
          title={m.computers_no_sessions_yet({}, { locale })}
        />
      </div>
    );
  }

  return (
    <div
      className="flex flex-1 flex-col divide-y divide-line-soft overflow-y-auto"
      data-testid="phone-sessions-list"
    >
      {sessions.map(session => {
        const title = titleOf(session);
        const projectName = session.workspace_id
          ? (workspaceNameById.get(session.workspace_id) ??
            session.workspace_path ??
            m.computers_project({}, { locale }))
          : m.computers_user({}, { locale });
        const reason = pendingInteractionReason(session);
        const tone = sessionStatusTone(session);
        const statusText = sessionStatusLabel(session, locale);
        const age = formatUpdatedAge(session.updated_at, locale);

        return (
          <button
            className="flex min-h-16 w-full items-center gap-3 px-4 py-3 text-start transition-colors hover:bg-surface-2 active:bg-surface-2 focus-visible:shadow-focus-inset focus-visible:outline-none"
            data-session-id={session.id}
            key={session.id}
            onClick={() => onOpenSession(session)}
            type="button"
          >
            <StatusDot className="shrink-0" size="default" tone={tone} />
            <div className="flex min-w-0 flex-1 flex-col gap-0.5">
              <div className="flex items-center justify-between gap-2">
                <span className="min-w-0 line-clamp-2 wrap-anywhere text-body font-medium text-fg-strong">
                  {title}
                </span>
                {age ? (
                  <span className="shrink-0 text-eyebrow text-faint tabular-nums">{age}</span>
                ) : null}
              </div>
              <div className="flex items-center gap-1.5 text-eyebrow text-subtle">
                <span className="truncate">{projectName}</span>
                <span aria-hidden="true" className="text-faint">
                  ·
                </span>
                <span
                  className={cn(
                    "shrink-0",
                    tone === "warning" && "font-medium text-attn",
                    tone === "destructive" && "font-medium text-destructive"
                  )}
                >
                  {statusText}
                </span>
              </div>
              {reason ? (
                <p className="mt-0.5 wrap-anywhere text-small-body text-muted-foreground">
                  {reason}
                </p>
              ) : null}
            </div>
            <ChevronRight aria-hidden="true" className="size-4 shrink-0 text-faint" />
          </button>
        );
      })}
    </div>
  );
}

export interface HostedPhoneApprovalsPaneProps {
  approvals: readonly HostedPhoneApprovalItem[];
  pendingIds: ReadonlySet<string>;
  onApprove: (item: HostedPhoneApprovalItem) => void;
  onDeny: (item: HostedPhoneApprovalItem) => void;
  onOpenSession: (sessionId: string) => void;
}

/**
 * Compact phone Approvals tab (`< 1024px`, U8): surfaces pending command approvals
 * across sessions on this hosted computer with one-tap Approve / Deny.
 */
export function HostedPhoneApprovalsPane({
  approvals,
  pendingIds,
  onApprove,
  onDeny,
  onOpenSession,
}: HostedPhoneApprovalsPaneProps) {
  const locale = useLocale();

  if (approvals.length === 0) {
    return (
      <div
        className="flex flex-1 items-center-safe justify-center overflow-y-auto p-6"
        data-testid="phone-approvals-empty"
      >
        <Empty
          description={m.computers_pending_tool_and_command_approvals_from_your_sessions(
            {},
            { locale }
          )}
          icon={CircleCheck}
          title={m.computers_no_pending_approvals({}, { locale })}
        />
      </div>
    );
  }

  return (
    <div
      className="flex flex-1 flex-col gap-3 overflow-y-auto p-4"
      data-testid="phone-approvals-list"
    >
      {approvals.map(item => {
        const busy = pendingIds.has(item.id);
        return (
          <div
            className="flex flex-col gap-3 rounded-lg border border-line bg-surface p-3.5"
            data-approval-request-id={item.id}
            key={item.id}
          >
            <div className="flex items-start justify-between gap-2">
              <div className="min-w-0">
                <div className="flex items-center gap-1.5">
                  <ShieldAlert aria-hidden="true" className="size-3.5 shrink-0 text-attn" />
                  <span className="min-w-0 wrap-anywhere text-small-body font-medium text-fg-strong">
                    {item.sessionTitle}
                  </span>
                </div>
                <span className="wrap-anywhere text-eyebrow text-subtle">{item.projectName}</span>
              </div>
              <Pill size="xs" tone="warning">
                {item.kind === "permission"
                  ? m.computers_approval({}, { locale })
                  : m.computers_question({}, { locale })}
              </Pill>
            </div>

            <div className="rounded-md border border-line-soft bg-code-bg px-3 py-2 whitespace-pre-wrap wrap-anywhere select-text font-mono text-mono-id text-fg">
              {item.command || item.title}
            </div>

            {item.kind === "permission" ? (
              <div className="flex items-center gap-2">
                <Button
                  className="min-h-11 flex-1"
                  disabled={busy}
                  onClick={() => onDeny(item)}
                  size="sm"
                  type="button"
                  variant="outline"
                >
                  <X aria-hidden="true" className="size-3.5" />
                  {m.computers_deny({}, { locale })}
                </Button>
                <Button
                  className="min-h-11 flex-1"
                  disabled={busy}
                  onClick={() => onApprove(item)}
                  size="sm"
                  type="button"
                >
                  <Check aria-hidden="true" className="size-3.5" />
                  {m.computers_approve_9({}, { locale })}
                </Button>
              </div>
            ) : (
              <Button
                className="min-h-11 w-full"
                onClick={() => onOpenSession(item.sessionId)}
                size="sm"
                type="button"
                variant="secondary"
              >
                <TerminalSquare aria-hidden="true" className="size-3.5" />
                {m.computers_open_session_to_answer({}, { locale })}
              </Button>
            )}
          </div>
        );
      })}
    </div>
  );
}
