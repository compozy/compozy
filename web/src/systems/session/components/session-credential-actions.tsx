import * as m from "@compozy/i18n/messages/credentials";
import { useLocale } from "@compozy/i18n/react";
import {
  Button,
  Dock,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
  Spinner,
} from "@compozy/ui";

import { approvalTimeText } from "@/systems/credentials";

import type { SessionCredentialRequestProps } from "./session-credential-request";

export interface SessionCredentialActionsProps extends SessionCredentialRequestProps {
  seconds: number;
  onSecondsChange: (seconds: number) => void;
}

/** The decision. Neither button has a shortcut, and none is the default of a form. */
export function SessionCredentialActions(props: SessionCredentialActionsProps) {
  const { item, device, seconds, onSecondsChange, onDeny } = props;
  const locale = useLocale();
  const ready = item.state.kind === "ready";
  const denying = item.state.kind === "sending" && item.state.decision === "deny";
  return (
    <Dock.Actions className="shrink-0 flex-wrap px-3 pb-2.5">
      {item.subject && device.key ? (
        <ApprovalTime
          disabled={!ready}
          offered={item.request.offered_seconds ?? []}
          onChange={onSecondsChange}
          seconds={seconds}
        />
      ) : null}
      <div className="ml-auto flex items-center gap-2">
        <Button
          aria-busy={denying || undefined}
          disabled={!ready}
          onClick={() => onDeny(item)}
          size="sm"
          type="button"
          variant="secondary"
        >
          {denying ? <Spinner className="size-3.5" /> : null}
          {m.credentials_deny({}, { locale })}
        </Button>
        <PrimaryAction {...props} />
      </div>
    </Dock.Actions>
  );
}

/** Approve, or Set up while this device can't approve. */
function PrimaryAction({
  item,
  device,
  offline,
  seconds,
  onApprove,
  onSetUp,
}: SessionCredentialActionsProps) {
  const locale = useLocale();
  if (!item.subject || device.offer?.kind === "no-device-key") return null;
  if (device.offer)
    return (
      <Button onClick={onSetUp} size="sm" type="button" variant="primary">
        {m.credentials_set_up({}, { locale })}
      </Button>
    );
  const { state } = item;
  const sending = state.kind === "sending" && state.decision === "approve";
  const retries = state.kind === "ready" && state.notice?.kind === "unsent";
  return (
    <Button
      aria-busy={sending || undefined}
      disabled={state.kind !== "ready" || offline || !device.key}
      onClick={() => onApprove(item, { scope: seconds > 0 ? "session" : "once", seconds })}
      size="sm"
      type="button"
      variant="primary"
    >
      {sending ? <Spinner className="size-3.5" /> : null}
      {retries ? m.credentials_try_again({}, { locale }) : m.credentials_approve({}, { locale })}
    </Button>
  );
}

function ApprovalTime({
  offered,
  seconds,
  disabled,
  onChange,
}: {
  offered: readonly number[];
  seconds: number;
  disabled: boolean;
  onChange: (seconds: number) => void;
}) {
  const locale = useLocale();
  if (offered.length === 0) return null;
  return (
    <Select
      disabled={disabled}
      onValueChange={value => onChange(Number(value ?? 0))}
      value={String(seconds)}
    >
      <SelectTrigger
        aria-label={m.credentials_approval_time({}, { locale })}
        className="w-auto"
        size="sm"
      >
        <SelectValue>{approvalTimeText(seconds, locale)}</SelectValue>
      </SelectTrigger>
      <SelectContent>
        {[0, ...offered.filter(value => value > 0)].map(value => (
          <SelectItem key={value} value={String(value)}>
            {approvalTimeText(value, locale)}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  );
}
