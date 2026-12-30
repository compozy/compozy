import * as m from "@compozy/i18n/messages/mobile_needs_you";
import { useLocale } from "@compozy/i18n/react";
import { useRef, useState, type ReactNode } from "react";
import { AccessibilityInfo, ScrollView, View, type LayoutChangeEvent } from "react-native";
import { KeyboardAvoidingView } from "react-native-keyboard-controller";

import { Button, Surface, Text, TextField, useAnnouncement } from "@/components/ui";
import type { Approval, HeldAction } from "@/data/held-actions";
import { useNow } from "@/lib/use-now";

import { AskBody, CardHeader } from "./card-parts";
import { problemText } from "./interaction-copy";
import { displayValue, editsFor, fixedInput, heldFields } from "./held-fields";
import type { NeedsYouEntry } from "./needs-you-store";
import { HeldSummary } from "./held-summary";
import { terminalRisk, permissionToolName } from "./terminal-request";
import { useHeldDecision } from "./use-held-decision";

interface Props {
  entry: NeedsYouEntry;
  action: HeldAction;
  docked?: boolean;
  now?: Date;
  screen?: boolean;
  startEditing?: boolean;
  onEdit?(): void;
  onOpenSession?(): void;
}

export function HeldActionCard(props: Props) {
  const { entry, action: initial, docked = false, onEdit } = props;
  const decision = useHeldDecision(entry, initial, docked);
  const { action, issue, visible } = decision;
  const form = useDecisionForm(props, decision);
  const locale = useLocale();
  const l = { locale };
  const current = useNow();
  const now = props.now ?? current;
  const receipt = heldReceipt(props, decision, now, locale);
  useAnnouncement(heldAnnouncement(decision, receipt, locale));
  if (!visible) return null;
  const invalid = issueText(issue, entry.item.computerName, locale);
  const content = (
    <View className="gap-3">
      <HeldSummary docked={docked} action={action} now={now} receipt={receipt} />
      <HeldFields decision={decision} form={form} invalid={invalid} receipt={receipt} />
      {receipt && <HeldResult action={action} receipt={receipt} />}
      {decision.dismiss && !props.screen && (
        <Button
          size="sm"
          variant="ghost"
          label={m.mobile_needs_you_held_dismiss_result({}, l)}
          onPress={decision.dismiss}
        />
      )}
    </View>
  );
  const controls = receipt ? null : (
    <HeldControls
      decision={decision}
      invalid={form.fields.some(f => f.kind && f.path === issue?.field) ? null : invalid}
      form={form}
      onEdit={onEdit}
    />
  );
  return props.screen ? (
    <HeldScreen {...props} controls={controls}>
      {content}
    </HeldScreen>
  ) : (
    <View className="gap-3">
      <AskBody docked={docked}>{content}</AskBody>
      {controls}
    </View>
  );
}

export function HeldDockReceipt({ entry, action }: Pick<Props, "entry" | "action">) {
  const locale = useLocale();
  const decision = useHeldDecision(entry, action);
  const receipt = heldReceipt({ entry, action }, decision, useNow(), locale);
  useAnnouncement(decision.visible ? receipt : null);
  if (!decision.visible || !receipt) return null;
  return (
    <View className="gap-1 px-4.5 pt-2">
      <Text
        accessibilityLiveRegion="polite"
        tone={decision.action.approval?.execution_status === "failed" ? "destructive" : "secondary"}
      >
        {receipt}
      </Text>
    </View>
  );
}

type Decision = ReturnType<typeof useHeldDecision>;

function issueText(
  issue: Decision["issue"],
  computer: string,
  locale: ReturnType<typeof useLocale>
) {
  if (issue?.problem) return problemText(issue.problem, computer, locale);
  if (issue?.kind === "credentials")
    return m.mobile_needs_you_held_remove_credentials({}, { locale });
  if (issue?.kind === "unconfirmed") return m.mobile_needs_you_held_unconfirmed({}, { locale });
  if (issue?.kind === "invalid") return m.mobile_needs_you_held_invalid({}, { locale });
  return null;
}

function heldAnnouncement(
  { visible, busy, issue }: Decision,
  receipt: string | null,
  locale: ReturnType<typeof useLocale>
) {
  if (!visible) return null;
  if (receipt !== null) return receipt;
  if (busy) return m.mobile_needs_you_held_submitting({}, { locale });
  return issue?.kind === "offline" ? m.mobile_needs_you_held_offline({}, { locale }) : null;
}

function heldReceipt(
  { entry, action: initial }: Props,
  { action, other }: Decision,
  now: Date,
  locale: ReturnType<typeof useLocale>
) {
  const l = { locale };
  const { approval, operation } = action;
  const phase = approval?.execution_status;
  const expiry = approval?.expires_at ? new Date(approval.expires_at) : null;
  const expired =
    approval?.approval_status === "timeout" ||
    (approval?.approval_status === "pending" && expiry && +expiry <= +now);
  if (
    approval?.error &&
    typeof approval.error === "object" &&
    "code" in approval.error &&
    approval.error.code === "approval_no_longer_valid"
  )
    return m.mobile_needs_you_held_changed({}, l);
  if (expired) return m.mobile_needs_you_held_expired({}, l);
  if (phase === "failed") return m.mobile_needs_you_held_failed({}, l);
  if (operation?.state === "unavailable") return m.mobile_needs_you_unavailable({}, l);
  if (operation?.state === "uncertain") return null;
  if (phase === "dispatching") return m.mobile_needs_you_held_sending({}, l);
  if (phase === "uncertain") return m.mobile_needs_you_held_unknown_result({}, l);
  if (other && approval?.approval_status === "approved")
    return approval?.edited
      ? m.mobile_needs_you_held_edited({}, l)
      : m.mobile_needs_you_held_other({}, l);
  if (operation?.state === "resolved")
    return operation.sent
      ? m.mobile_needs_you_held_sent({}, l)
      : m.mobile_needs_you_held_unsent({}, l);
  // A link can reopen this phone's own decision. The status has no device ID.
  if (action === initial && entry.phase.kind === "idle" && approval?.approval_status === "approved")
    return approval.edited
      ? m.mobile_needs_you_held_already_edited({}, l)
      : m.mobile_needs_you_held_already_approved({}, l);
  if (phase === "completed") return m.mobile_needs_you_held_done({}, l);
  switch (approval?.approval_status) {
    case "approved":
      return m.mobile_needs_you_held_approved({}, l);
    case "denied":
      return m.mobile_needs_you_held_denied({}, l);
    case "canceled":
      return m.mobile_needs_you_held_canceled({}, l);
    default:
      return null;
  }
}

function HeldResult({ action, receipt }: { action: HeldAction; receipt: string }) {
  const { approval } = action;
  const phase = approval?.execution_status;
  return (
    <>
      <Text
        accessibilityLiveRegion="polite"
        tone={
          phase === "failed" || phase === "uncertain"
            ? "destructive"
            : phase === "completed"
              ? "success"
              : "secondary"
        }
      >
        {receipt}
      </Text>
      {approval?.result != null && (
        <Text selectable variant="code">
          {displayValue(approval.result)}
        </Text>
      )}
    </>
  );
}

function useDecisionForm(props: Props, { action, clear }: Decision) {
  const [mode, setMode] = useState<"view" | "edit" | "deny">(props.startEditing ? "edit" : "view");
  const [draft, setDraft] = useState<Record<string, string>>({});
  const [note, setNote] = useState("");
  const fields = action.approval ? heldFields(action.approval) : [];
  const firstEditable = fields.find(field => field.kind);
  const editing = mode === "edit" && !!firstEditable;
  const denying = mode === "deny";
  const changeMode = (value: typeof mode) => {
    clear();
    setDraft({});
    setNote("");
    setMode(value);
  };
  return { fields, firstEditable, editing, denying, draft, note, setNote, setDraft, changeMode };
}

interface FormProps {
  decision: Decision;
  invalid: string | null;
  form: ReturnType<typeof useDecisionForm>;
}

function HeldFields({ decision, form, invalid, receipt }: FormProps & { receipt: string | null }) {
  const l = { locale: useLocale() };
  const {
    action: { approval },
    busy,
    issue,
    clear,
  } = decision;
  const { fields, editing, denying, draft, note, setNote, setDraft } = form;
  const fixed = approval && !fields.length ? fixedInput(approval) : "";
  return (
    <>
      {fields.map(field =>
        editing && !receipt && field.kind ? (
          <TextField
            key={field.path}
            label={field.label}
            autoFocus={field === form.firstEditable}
            disabled={busy}
            value={draft[field.path] ?? field.text}
            onChangeText={text => {
              clear();
              setDraft(previous => ({ ...previous, [field.path]: text }));
            }}
            multiline={field.kind === "multiline"}
            keyboardType={field.kind === "email_list" ? "email-address" : "default"}
            autoCapitalize="none"
            autoCorrect={false}
            error={issue?.field === field.path ? invalid : null}
          />
        ) : (
          <View key={field.path} className="gap-1">
            <Text variant="meta" tone="muted">
              {field.label}
            </Text>
            <Text selectable>{field.text}</Text>
          </View>
        )
      )}
      {!!fixed && (
        <Text variant="code" selectable>
          {fixed}
        </Text>
      )}
      {denying && !receipt && (
        <TextField
          autoFocus
          label={m.mobile_needs_you_held_note({}, l)}
          disabled={busy}
          value={note}
          onChangeText={setNote}
        />
      )}
    </>
  );
}

interface ControlProps extends FormProps {
  onEdit: Props["onEdit"];
}

function HeldControls({ decision, invalid, form, onEdit }: ControlProps) {
  const l = { locale: useLocale() };
  const { action, busy, issue, send } = decision;
  const { approval, operation } = action;
  return (
    <View className="gap-2">
      {busy && (
        <Text accessibilityLiveRegion="polite">{m.mobile_needs_you_held_submitting({}, l)}</Text>
      )}
      {issue?.kind === "offline" && (
        <Text accessibilityLiveRegion="polite" tone="destructive">
          {m.mobile_needs_you_held_offline({}, l)}
        </Text>
      )}
      {!!invalid && (
        <Text accessibilityLiveRegion="polite" tone="destructive">
          {invalid}
        </Text>
      )}
      {operation ? (
        <>
          <Button
            label={m.mobile_needs_you_held_sent({}, l)}
            variant="secondary"
            disabled={busy}
            onPress={() => void send({ sent: true })}
          />
          <Button
            label={m.mobile_needs_you_held_unsent({}, l)}
            variant="secondary"
            disabled={busy}
            onPress={() => void send({ sent: false })}
          />
        </>
      ) : (
        approval?.approval_status === "pending" && (
          <ApprovalControls approval={approval} decision={decision} form={form} onEdit={onEdit} />
        )
      )}
    </View>
  );
}

type ApprovalControlProps = Omit<ControlProps, "invalid"> & { approval: Approval };

function approvalRisk(approval: Approval) {
  const input =
    approval.input && typeof approval.input === "object"
      ? (approval.input as Record<string, unknown>)
      : {};
  return terminalRisk(permissionToolName(null, approval.tool_id ?? ""), input);
}

function ApprovalSubmitButton({ approval, decision, form }: Omit<ApprovalControlProps, "onEdit">) {
  const l = { locale: useLocale() };
  const { busy, send } = decision;
  const { editing, denying, draft, note } = form;
  const edits = editing ? editsFor(approval, draft) : null;
  const risk = approvalRisk(approval);
  return denying ? (
    <Button
      disabled={busy}
      variant="destructive"
      label={m.mobile_needs_you_held_deny({}, l)}
      onPress={() =>
        void send({ decision: "denied", ...(note.trim() ? { note: note.trim() } : {}) })
      }
    />
  ) : (
    <Button
      disabled={busy || (!!edits && !Object.keys(edits).length)}
      variant={risk === "irreversible" ? "destructive" : "primary"}
      label={
        editing ? m.mobile_needs_you_held_version({}, l) : m.mobile_needs_you_held_approve({}, l)
      }
      onPress={() =>
        void send({
          decision: "approved",
          ...(edits ? { edits } : {}),
        })
      }
    />
  );
}

function ApprovalControls({ approval, decision, form, onEdit }: ApprovalControlProps) {
  const l = { locale: useLocale() };
  const { busy } = decision;
  const { firstEditable, editing, denying, changeMode } = form;
  const returnFocus = useRef(false);
  return (
    <>
      <ApprovalSubmitButton approval={approval} decision={decision} form={form} />
      {editing || denying ? (
        <Button
          disabled={busy}
          variant="ghost"
          label={
            editing ? m.mobile_needs_you_held_discard({}, l) : m.mobile_needs_you_held_cancel({}, l)
          }
          onPress={() => {
            returnFocus.current = editing;
            changeMode("view");
          }}
        />
      ) : (
        <View className="flex-row gap-2">
          {firstEditable && (
            <Button
              className="flex-1"
              variant="secondary"
              disabled={busy}
              label={m.mobile_needs_you_held_edit({}, l)}
              onLayout={({ currentTarget }) => {
                if (returnFocus.current) {
                  returnFocus.current = false;
                  focusEditButton(currentTarget);
                }
              }}
              onPress={onEdit ?? (() => changeMode("edit"))}
            />
          )}
          <Button
            className="flex-1"
            variant="secondary"
            disabled={busy}
            label={m.mobile_needs_you_held_deny({}, l)}
            onPress={() => changeMode("deny")}
          />
        </View>
      )}
    </>
  );
}

function focusEditButton(target: LayoutChangeEvent["currentTarget"]) {
  if (typeof target === "number") {
    AccessibilityInfo.setAccessibilityFocus(target);
    return;
  }
  if (!target) return;
  target.focus();
  AccessibilityInfo.sendAccessibilityEvent(target, "focus");
}

function HeldScreen({
  entry,
  now,
  onOpenSession,
  controls,
  children,
}: Props & { controls: ReactNode; children: ReactNode }) {
  return (
    <KeyboardAvoidingView behavior="padding" automaticOffset style={{ flex: 1 }}>
      <ScrollView
        className="flex-1 bg-background"
        contentContainerClassName="p-4"
        keyboardShouldPersistTaps="handled"
        contentInsetAdjustmentBehavior="automatic"
      >
        <Surface className="gap-3">
          <CardHeader entry={entry} now={now} onOpenSession={onOpenSession} />
          {children}
        </Surface>
      </ScrollView>
      {controls && <View className="bg-background p-4">{controls}</View>}
    </KeyboardAvoidingView>
  );
}
