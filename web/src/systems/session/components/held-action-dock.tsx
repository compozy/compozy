import type { components } from "@compozy/client";
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/transcript_cards";
import { useLocale } from "@compozy/i18n/react";
import { Button, Dock, Input, KindIcon, Receipt } from "@compozy/ui";
import { Check, TriangleAlert, X } from "@compozy/ui/icons";
import { useSelector, useStore } from "@xstate/store-react";
import { useLayoutEffect, useRef } from "react";

import { useSecondClock } from "@/hooks/use-second-clock";
import { TerminalApprovalDetail } from "@/systems/terminal/components/terminal-approval-detail";
import { terminalPermissionDetail } from "@/systems/terminal/lib/terminal-permission";
import type { ComponentToolApprovalStatus } from "../adapters/session-component-api";
import { getToolIcon } from "../lib/tool-labels";
import { heldActionLogic } from "../stores/held-action-store";
import {
  actionFields,
  actionText,
  changedFields,
  EditableActionFields,
} from "./editable-action-fields";

export interface HeldActionDockProps {
  approval: ComponentToolApprovalStatus;
  isSubmitting: boolean;
  decide: (request: components["schemas"]["ResolveToolApprovalRequest"]) => void;
  decidedElsewhere?: boolean;
  announce?: boolean;
  fieldErrors?: Record<string, string>;
  error?: string;
  onOpenTurn?: () => void;
  onDismiss?: () => void;
  countLabel?: string | null;
}

type ReceiptProps = Pick<
  HeldActionDockProps,
  "approval" | "onOpenTurn" | "decidedElsewhere" | "onDismiss"
>;

function duration(ms: number) {
  if (ms >= 86_400_000) return { value: ms / 86_400_000, unit: "day" } as const;
  if (ms >= 3_600_000) return { value: ms / 3_600_000, unit: "hour" } as const;
  if (ms >= 60_000) return { value: ms / 60_000, unit: "minute" } as const;
  return { value: Math.max(ms, 0) / 1000, unit: "second" } as const;
}

function dateLabel(iso: string, locale: Locale) {
  return new Intl.DateTimeFormat(locale, { dateStyle: "medium", timeStyle: "short" }).format(
    Date.parse(iso)
  );
}

function WaitingTime({ approval }: Pick<HeldActionDockProps, "approval">) {
  const locale = useLocale();
  const now = useSecondClock();
  const since = Date.parse(approval.requested_at ?? "");
  const until = Date.parse(approval.expires_at ?? "");
  const age = duration(now - since);
  const remaining = duration(until - now);
  const labels: string[] = [];
  if (Number.isFinite(since)) {
    const elapsed = new Intl.NumberFormat(locale, {
      style: "unit",
      unit: age.unit,
      unitDisplay: "short",
    }).format(Math.floor(age.value));
    labels.push(m.transcript_cards_held_waiting({ elapsed }, { locale }));
  }
  if (Number.isFinite(until) && until > now) {
    const time = new Intl.RelativeTimeFormat(locale).format(
      Math.ceil(remaining.value),
      remaining.unit
    );
    labels.push(m.transcript_cards_held_expires({ time }, { locale }));
  }
  const exact =
    approval.expires_at && Number.isFinite(until)
      ? dateLabel(approval.expires_at, locale)
      : undefined;
  if (exact && until <= now)
    labels.push(m.transcript_cards_held_deadline({ time: exact }, { locale }));
  return labels.length ? (
    <Dock.Meta title={exact} className={until - now < 3600000 ? "text-warning" : undefined}>
      {labels.join(" · ")}
    </Dock.Meta>
  ) : null;
}

function outcome(approval: ComponentToolApprovalStatus, locale: Locale) {
  const {
    approval_status: status,
    execution_status: execution,
    error,
    grant_state: grant,
  } = approval;
  if (status === "timeout") return m.transcript_cards_held_timeout({}, { locale });
  if (status === "denied") return m.transcript_cards_held_denied({}, { locale });
  if (status === "canceled") return m.transcript_cards_held_canceled({}, { locale });
  if (execution === "uncertain") return m.transcript_cards_held_uncertain({}, { locale });
  if (
    error &&
    typeof error === "object" &&
    "code" in error &&
    error.code === "approval_no_longer_valid"
  )
    return m.transcript_cards_held_rule({}, { locale });
  if (execution === "failed") return m.transcript_cards_held_failed({}, { locale });
  if (execution === "completed") return m.transcript_cards_held_done({}, { locale });
  if (execution === "dispatching") return m.transcript_cards_held_sending({}, { locale });
  if (grant === "expired") return m.transcript_cards_held_grant_expired({}, { locale });
  if (grant === "used") return m.transcript_cards_held_grant_used({}, { locale });
  return m.transcript_cards_held_approved({}, { locale });
}

export function HeldActionReceipt({
  approval,
  onOpenTurn,
  decidedElsewhere,
  onDismiss,
}: ReceiptProps) {
  const locale = useLocale();
  const {
    approval_status: status,
    execution_status: execution,
    expires_at: expires,
    result,
    note,
  } = approval;
  const uncertain = execution === "uncertain";
  const failed =
    status !== "approved" || execution === "failed" || approval.grant_state === "expired";
  const message = outcome(approval, locale);
  const conflict =
    decidedElsewhere && status === "approved"
      ? approval.edited
        ? m.transcript_cards_held_edited_elsewhere({}, { locale })
        : m.transcript_cards_held_elsewhere({}, { locale })
      : null;
  return (
    <div className="flex min-w-0 flex-col gap-1 wrap-anywhere" data-testid="held-action-receipt">
      <Receipt
        wrap
        tone={failed || uncertain ? "rejected" : execution === "completed" ? "allowed" : "neutral"}
        icon={uncertain ? <TriangleAlert /> : failed ? <X /> : <Check />}
      >
        <b>{approval.title || approval.tool_id}</b> {conflict ? <>{conflict} </> : null}
        {conflict && !execution ? null : (
          <span className={uncertain ? "text-destructive" : undefined}>{message}</span>
        )}
        {note ? " " + note : null}
      </Receipt>
      {status === "timeout" && expires && Number.isFinite(Date.parse(expires)) ? (
        <Dock.Meta>
          <time dateTime={expires}>
            {m.transcript_cards_held_expired_at({ time: dateLabel(expires, locale) }, { locale })}
          </time>
        </Dock.Meta>
      ) : null}
      {approval.edited && approval.input != null ? (
        <Dock.Pre tabIndex={0}>{actionText(approval.input)}</Dock.Pre>
      ) : null}
      {result != null ? <Dock.Pre tabIndex={0}>{actionText(result)}</Dock.Pre> : null}
      {execution !== "dispatching" && (onOpenTurn || onDismiss) ? (
        <Dock.Actions className="justify-end">
          {onOpenTurn ? (
            <Button variant="ghost" onClick={onOpenTurn}>
              {m.transcript_cards_held_turn({}, { locale })}
            </Button>
          ) : null}
          {onDismiss ? (
            <Button variant="ghost" onClick={onDismiss}>
              {m.transcript_cards_held_close({}, { locale })}
            </Button>
          ) : null}
        </Dock.Actions>
      ) : null}
    </div>
  );
}

export function HeldActionDock(props: HeldActionDockProps) {
  const locale = useLocale();
  const { approval } = props;
  const pending = approval.approval_status === "pending" && !props.decidedElsewhere;
  return (
    <Dock
      data-testid="held-action-dock"
      role="region"
      aria-label={m.transcript_cards_permission_required({}, { locale })}
      className="min-w-0 max-h-[50dvh] overflow-y-auto wrap-anywhere"
    >
      {pending ? <HeldActionForm key={approval.approval_id} {...props} /> : null}
      <div aria-live="polite" aria-atomic="true" className="empty:sr-only">
        {pending ? null : <HeldActionReceipt {...props} />}
      </div>
    </Dock>
  );
}

function HeldActionForm({
  approval,
  decide,
  isSubmitting,
  fieldErrors,
  error,
  countLabel,
  announce,
}: HeldActionDockProps) {
  const locale = useLocale();
  const store = useStore(heldActionLogic);
  const { mode, edits, note, submitted } = useSelector(store, state => state.context);
  const editing = mode === "edit";
  const denying = mode === "deny";
  const fields = actionFields(approval);
  const terminal =
    !fields.length &&
    approval.input &&
    typeof approval.input === "object" &&
    !Array.isArray(approval.input)
      ? terminalPermissionDetail(approval.tool_id ?? "", approval.input as Record<string, unknown>)
      : null;
  const irreversible = terminal?.kind === "exec" && terminal.risk === "irreversible";
  const changes = changedFields(fields, edits);
  const form = useRef<HTMLDivElement>(null);
  const editButton = useRef<HTMLButtonElement>(null);
  const denyButton = useRef<HTMLButtonElement>(null);
  const previous = useRef(mode);
  useLayoutEffect(() => {
    if (mode !== "view") form.current?.querySelector<HTMLElement>("input, textarea")?.focus();
    else if (previous.current === "edit") editButton.current?.focus();
    else if (previous.current === "deny") denyButton.current?.focus();
    previous.current = mode;
  }, [mode]);
  const why = m.transcript_cards_held_why({}, { locale });
  const title =
    approval.title || approval.tool_id || m.transcript_cards_permission_required({}, { locale });
  const hasChanges = Boolean(Object.keys(changes).length);
  return (
    <>
      <Dock.Head className="flex-nowrap">
        <KindIcon icon={getToolIcon(approval.tool_id ?? "")} tone="well" />
        <div className="flex min-w-0 flex-1 flex-col gap-0.5">
          <Dock.Title role={announce ? "alert" : undefined} multiline>
            {title}
          </Dock.Title>
          {approval.reason ? <Dock.Meta className="mt-0">{approval.reason}</Dock.Meta> : null}
          <WaitingTime approval={approval} />
        </div>
        {countLabel ? <Dock.Count>{countLabel}</Dock.Count> : null}
      </Dock.Head>
      <div ref={form} className="flex min-w-0 flex-col gap-3">
        {terminal ? (
          <TerminalApprovalDetail detail={terminal} />
        ) : fields.length ? (
          <EditableActionFields
            fields={fields}
            disabled={isSubmitting}
            edits={editing ? edits : undefined}
            onChange={store.trigger.change}
            fieldErrors={submitted === edits ? fieldErrors : undefined}
          />
        ) : approval.input != null ? (
          <Dock.Pre tabIndex={0}>{actionText(approval.input)}</Dock.Pre>
        ) : null}
        {denying ? (
          <Input
            aria-label={why}
            placeholder={why}
            value={note}
            disabled={isSubmitting}
            onChange={event => store.trigger.explain({ note: event.currentTarget.value })}
          />
        ) : null}
      </div>
      <Dock.Actions className="flex-wrap justify-end border-t border-line pt-3">
        {mode === "view" ? (
          <>
            <Button
              ref={denyButton}
              disabled={isSubmitting}
              variant="secondary"
              onClick={() => store.trigger.deny()}
            >
              {m.transcript_cards_held_deny({}, { locale })}
            </Button>
            {fields.some(field => field.kind) ? (
              <Button
                ref={editButton}
                disabled={isSubmitting}
                variant="secondary"
                onClick={() => store.trigger.edit()}
              >
                {m.transcript_cards_held_edit({}, { locale })}
              </Button>
            ) : null}
            <Button
              disabled={isSubmitting}
              variant={irreversible ? "destructive" : "primary"}
              onClick={() => decide({ decision: "approved" })}
            >
              {m.transcript_cards_held_approve({}, { locale })}
            </Button>
          </>
        ) : (
          <>
            <Button
              disabled={isSubmitting}
              variant="secondary"
              onClick={() => store.trigger.discard()}
            >
              {editing
                ? m.transcript_cards_held_discard({}, { locale })
                : m.transcript_cards_held_cancel({}, { locale })}
            </Button>
            {editing ? (
              <Button
                disabled={isSubmitting || !hasChanges}
                variant="primary"
                onClick={() => {
                  store.trigger.submit();
                  decide({ decision: "approved", edits: changes });
                }}
              >
                {m.transcript_cards_held_version({}, { locale })}
              </Button>
            ) : (
              <Button
                disabled={isSubmitting}
                variant="destructive"
                onClick={() =>
                  decide({ decision: "denied", ...(note.trim() ? { note: note.trim() } : {}) })
                }
              >
                {m.transcript_cards_held_deny({}, { locale })}
              </Button>
            )}
          </>
        )}
      </Dock.Actions>
      <div role="status" className="empty:sr-only">
        {isSubmitting ? (
          <Dock.Status>{m.transcript_cards_submitting_decision({}, { locale })}</Dock.Status>
        ) : error && (!fieldErrors || submitted === edits) ? (
          <Dock.Status tone="destructive">{error}</Dock.Status>
        ) : null}
      </div>
    </>
  );
}
