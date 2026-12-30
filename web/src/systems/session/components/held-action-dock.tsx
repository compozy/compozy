import type { components } from "@compozy/client";
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/transcript_cards";
import { useLocale } from "@compozy/i18n/react";
import { Button, Dock, Input, KindIcon, Receipt } from "@compozy/ui";
import { Check, TriangleAlert, X } from "@compozy/ui/icons";
import { useSelector, useStore } from "@xstate/store-react";
import type { ComponentProps } from "react";

import { useSecondClock } from "@/hooks/use-second-clock";
import { TerminalApprovalDetail } from "@/systems/terminal/components/terminal-approval-detail";
import { terminalPermissionDetail } from "@/systems/terminal/lib/terminal-permission";
import type { ComponentToolApprovalStatus } from "../adapters/session-component-api";
import { useHeldActionFocus } from "../hooks/use-held-action-focus";
import { actionFields, actionText, changedFields } from "../lib/held-action-fields";
import { getToolIcon } from "../lib/tool-labels";
import { heldActionLogic } from "../stores/held-action-store";
import { EditableActionFields } from "./editable-action-fields";

export interface HeldActionDockProps {
  approval: ComponentToolApprovalStatus;
  isSubmitting: boolean;
  checking?: boolean;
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

const dateStyle = { dateStyle: "medium", timeStyle: "short" } as const;
const unitStyle = { style: "unit", unitDisplay: "short" } as const;
const formats = {
  en: {
    date: new Intl.DateTimeFormat("en", dateStyle),
    remaining: new Intl.RelativeTimeFormat("en"),
    day: new Intl.NumberFormat("en", { ...unitStyle, unit: "day" }),
    hour: new Intl.NumberFormat("en", { ...unitStyle, unit: "hour" }),
    minute: new Intl.NumberFormat("en", { ...unitStyle, unit: "minute" }),
    second: new Intl.NumberFormat("en", { ...unitStyle, unit: "second" }),
  },
  "pt-BR": {
    date: new Intl.DateTimeFormat("pt-BR", dateStyle),
    remaining: new Intl.RelativeTimeFormat("pt-BR"),
    day: new Intl.NumberFormat("pt-BR", { ...unitStyle, unit: "day" }),
    hour: new Intl.NumberFormat("pt-BR", { ...unitStyle, unit: "hour" }),
    minute: new Intl.NumberFormat("pt-BR", { ...unitStyle, unit: "minute" }),
    second: new Intl.NumberFormat("pt-BR", { ...unitStyle, unit: "second" }),
  },
};

function duration(ms: number) {
  if (ms >= 86_400_000) return { value: ms / 86_400_000, unit: "day" } as const;
  if (ms >= 3_600_000) return { value: ms / 3_600_000, unit: "hour" } as const;
  if (ms >= 60_000) return { value: ms / 60_000, unit: "minute" } as const;
  return { value: Math.max(ms, 0) / 1000, unit: "second" } as const;
}

function dateLabel(iso: string, locale: Locale) {
  return formats[locale].date.format(Date.parse(iso));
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
    const elapsed = formats[locale][age.unit].format(Math.floor(age.value));
    labels.push(m.transcript_cards_held_waiting({ elapsed }, { locale }));
  }
  if (Number.isFinite(until) && until > now) {
    const time = formats[locale].remaining.format(Math.ceil(remaining.value), remaining.unit);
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

function decisionElsewhere(approval: ComponentToolApprovalStatus, locale: Locale) {
  if (approval.approval_status !== "approved") return null;
  return approval.edited
    ? m.transcript_cards_held_edited_elsewhere({}, { locale })
    : m.transcript_cards_held_elsewhere({}, { locale });
}

function receiptAppearance(approval: ComponentToolApprovalStatus) {
  const { approval_status: status, execution_status: execution, grant_state: grant } = approval;
  if (execution === "uncertain") {
    return { tone: "rejected", Icon: TriangleAlert } as const;
  }
  if (status !== "approved" || execution === "failed" || grant === "expired") {
    return { tone: "rejected", Icon: X } as const;
  }
  return { tone: execution === "completed" ? "allowed" : "neutral", Icon: Check } as const;
}

function HeldDecision({
  approval,
  decidedElsewhere,
}: Pick<ReceiptProps, "approval" | "decidedElsewhere">) {
  const locale = useLocale();
  const { execution_status: execution, note } = approval;
  const { tone, Icon } = receiptAppearance(approval);
  const message = outcome(approval, locale);
  const conflict = decidedElsewhere ? decisionElsewhere(approval, locale) : null;
  return (
    <Receipt wrap tone={tone} icon={<Icon />}>
      <b>{approval.title || approval.tool_id}</b> {conflict ? <>{conflict} </> : null}
      {conflict && !execution ? null : (
        <span className={execution === "uncertain" ? "text-destructive" : undefined}>
          {message}
        </span>
      )}
      {note ? " " + note : null}
    </Receipt>
  );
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
  } = approval;
  return (
    <div className="flex min-w-0 flex-col gap-1 wrap-anywhere" data-testid="held-action-receipt">
      <HeldDecision approval={approval} decidedElsewhere={decidedElsewhere} />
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

function HeldActionHeading({
  approval,
  announce,
  countLabel,
}: Pick<HeldActionDockProps, "approval" | "announce" | "countLabel">) {
  const locale = useLocale();
  const title =
    approval.title || approval.tool_id || m.transcript_cards_permission_required({}, { locale });
  return (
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
  );
}

function heldTerminal(approval: ComponentToolApprovalStatus) {
  const { input } = approval;
  if (!input || typeof input !== "object" || Array.isArray(input)) return null;
  return terminalPermissionDetail(approval.tool_id ?? "", input as Record<string, unknown>);
}

function HeldSubmission({
  isSubmitting,
  error,
}: Pick<HeldActionDockProps, "isSubmitting" | "error">) {
  const locale = useLocale();
  return (
    <div role="status" className="empty:sr-only">
      {isSubmitting ? (
        <Dock.Status>{m.transcript_cards_submitting_decision({}, { locale })}</Dock.Status>
      ) : error ? (
        <Dock.Status tone="destructive">{error}</Dock.Status>
      ) : null}
    </div>
  );
}

function HeldDraftActions({
  isSubmitting,
  editing,
  changes,
  note,
  discard,
  submit,
  decide,
}: Pick<HeldActionDockProps, "isSubmitting" | "decide"> & {
  editing: boolean;
  changes: ReturnType<typeof changedFields>;
  note: string;
  discard: () => void;
  submit: () => void;
}) {
  const locale = useLocale();
  const hasChanges = Boolean(Object.keys(changes).length);
  return (
    <>
      <Button disabled={isSubmitting} variant="secondary" onClick={discard}>
        {editing
          ? m.transcript_cards_held_discard({}, { locale })
          : m.transcript_cards_held_cancel({}, { locale })}
      </Button>
      {editing ? (
        <Button
          disabled={isSubmitting || !hasChanges}
          variant="primary"
          onClick={() => {
            submit();
            decide({ decision: "approved", edits: changes });
          }}
        >
          {m.transcript_cards_held_version({}, { locale })}
        </Button>
      ) : (
        <Button
          disabled={isSubmitting}
          variant="destructive"
          onClick={() => {
            submit();
            decide({ decision: "denied", ...(note.trim() ? { note: note.trim() } : {}) });
          }}
        >
          {m.transcript_cards_held_deny({}, { locale })}
        </Button>
      )}
    </>
  );
}

function heldActionDetails(approval: ComponentToolApprovalStatus) {
  const fields = actionFields(approval);
  const terminal = fields.length ? null : heldTerminal(approval);
  const irreversible = terminal?.kind === "exec" && terminal.risk === "irreversible";
  return { fields, terminal, irreversible };
}

function HeldActionInput({
  approval,
  terminal,
  ...fieldProps
}: ComponentProps<typeof EditableActionFields> & {
  approval: ComponentToolApprovalStatus;
  terminal: ReturnType<typeof heldTerminal>;
}) {
  if (terminal) {
    return (
      <TerminalApprovalDetail detail={terminal} hasGateReason={Boolean(approval.reason?.trim())} />
    );
  }
  if (fieldProps.fields.length) return <EditableActionFields {...fieldProps} />;
  if (approval.input == null) return null;
  return <Dock.Pre tabIndex={0}>{actionText(approval.input)}</Dock.Pre>;
}

function HeldActionForm({
  approval,
  decide,
  isSubmitting: submitting,
  checking,
  fieldErrors,
  error,
  countLabel,
  announce,
}: HeldActionDockProps) {
  const locale = useLocale();
  const store = useStore(heldActionLogic);
  const isSubmitting = submitting || Boolean(checking);
  const { mode, edits, note, submitted } = useSelector(store, state => state.context);
  const editing = mode === "edit";
  const denying = mode === "deny";
  const { fields, terminal, irreversible } = heldActionDetails(approval);
  const changes = changedFields(fields, edits);
  const { form, editButton, denyButton } = useHeldActionFocus(mode);
  const why = m.transcript_cards_held_why({}, { locale });
  return (
    <>
      <HeldActionHeading approval={approval} announce={announce} countLabel={countLabel} />
      <div ref={form} className="flex min-w-0 flex-col gap-3">
        <HeldActionInput
          approval={approval}
          terminal={terminal}
          fields={fields}
          disabled={isSubmitting}
          edits={editing ? edits : undefined}
          onChange={store.trigger.change}
          fieldErrors={submitted === edits ? fieldErrors : undefined}
        />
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
              onClick={() => {
                store.trigger.submit();
                decide({ decision: "approved" });
              }}
            >
              {m.transcript_cards_held_approve({}, { locale })}
            </Button>
          </>
        ) : (
          <HeldDraftActions
            isSubmitting={isSubmitting}
            editing={editing}
            changes={changes}
            note={note}
            discard={() => store.trigger.discard()}
            submit={() => store.trigger.submit()}
            decide={decide}
          />
        )}
      </Dock.Actions>
      <HeldSubmission isSubmitting={submitting} error={submitted === edits ? error : undefined} />
    </>
  );
}
