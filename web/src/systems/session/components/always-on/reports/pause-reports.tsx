import * as m from "@compozy/i18n/messages/session_background";
import { useLocale } from "@compozy/i18n/react";
/**
 * S2 and the context and wake reports: why it stopped, what's waiting, and the one way forward.
 * Pure views; `unattended-pause-report.tsx` owns the resume they offer.
 */
import { Bell, Pause, Play } from "@compozy/ui/icons";
import { use, useState, type ReactNode } from "react";

import { Button, Receipt } from "@compozy/ui";

import { InlineCodeText } from "@/systems/agent/components/inline-code-text";

import { blockerPhrases, heldPhrase } from "../../../lib/session-pause";
import { SessionReportSendContext } from "../../../lib/session-report-send";
import type { ReportAgent } from "../../../lib/session-report-identity";
import { Notice } from "./report-entry";

/** The Resume control as it looks pending and failed; the caller owns the mutation. */
export function ResumeButton({
  label: providedLabel,
  pending = false,
  failed = false,
  reason,
  disabled = false,
  onResume,
}: {
  label?: string;
  pending?: boolean;
  failed?: boolean;
  /** The daemon's reason for refusing, such as the active-agent cap. */
  reason?: string;
  disabled?: boolean;
  onResume?: () => void;
}) {
  const locale = useLocale();
  const label = providedLabel ?? m.session_background_resume({}, { locale });

  return (
    <span className="flex flex-wrap items-center gap-2">
      <Button disabled={pending || disabled} onClick={onResume} size="sm" type="button">
        <Play aria-hidden="true" />
        {pending ? m.session_background_resuming({}, { locale }) : label}
      </Button>
      {failed ? (
        <span className="text-small-body text-destructive" role="alert">
          {m.session_background_couldnt_resume({}, { locale })}{" "}
          {reason ? (
            <InlineCodeText text={reason} />
          ) : (
            m.session_background_try_again({}, { locale })
          )}
        </span>
      ) : null}
    </span>
  );
}

function AskAction({ prompt, children }: { prompt: string; children: ReactNode }) {
  const send = use(SessionReportSendContext);
  if (!send) return null;
  return (
    <Button onClick={() => send(prompt)} size="sm" type="button" variant="secondary">
      {children}
    </Button>
  );
}

/** The brake tripped: it stopped and says what's waiting. */
export function PauseNotice({
  agent,
  steps,
  held,
  when,
  action,
}: {
  agent: ReportAgent;
  /** The limit it reached; 0 when unknown. */
  steps: number;
  held: number;
  when: string;
  action?: ReactNode;
}) {
  const locale = useLocale();

  const waiting = heldPhrase(held, locale);
  return (
    <Notice
      actions={action}
      agent={agent}
      body={m.session_background_paused_after_steps(
        { steps: steps || m.session_background_many({}, { locale }) },
        { locale }
      )}
      detail={
        waiting ? (
          <p className="text-body text-fg">
            {waiting} {m.session_background_for_you_to_resume_2({}, { locale })}
          </p>
        ) : null
      }
      state="paused"
      title={m.session_background_paused_until_youre_back({}, { locale })}
      when={when}
    />
  );
}

/** What the report settles into once it runs again. */
export function ResumedReceipt({ agent }: { agent: ReportAgent }) {
  const locale = useLocale();

  return (
    <Receipt icon={<Play aria-hidden="true" />}>
      {m.session_background_you_resumed({}, { locale })} <b>{agent.label}</b>.
    </Receipt>
  );
}

/** A pause that's no longer the live one, or that another pause took over: a record, no action. */
export function PauseRecord({
  agent,
  steps,
  when,
}: {
  agent: ReportAgent;
  steps: number;
  when: string;
}) {
  const locale = useLocale();

  return (
    <Receipt icon={<Pause aria-hidden="true" />}>
      <b>{agent.label}</b> {m.session_background_paused_at({}, { locale })} {when}{" "}
      {m.session_background_after({}, { locale })}{" "}
      {steps || m.session_background_many({}, { locale })}{" "}
      {m.session_background_steps_without_you({}, { locale })}
    </Receipt>
  );
}

/** A wake it was waiting on never reached it (rule 21). */
export function WakeLostReport({
  agent,
  detail,
  when,
}: {
  agent: ReportAgent;
  detail: string | undefined;
  when: string;
}) {
  const locale = useLocale();

  const waitingFor = detail
    ? m.session_background_i_was_waiting_for_value({ value: detail.replace(/\.$/, "") }, { locale })
    : m.session_background_i_was_waiting({}, { locale });
  return (
    <Notice
      actions={
        <AskAction prompt="Check whether what you were waiting for happened, and tell me what you find.">
          {m.session_background_check_it_now({}, { locale })}
        </AskAction>
      }
      agent={agent}
      body={m.session_background_waiting_for_but_that_update_never_reached_me(
        { waiting_for: waitingFor },
        { locale }
      )}
      state="failed"
      title={m.session_background_a_wake_up_didnt_arrive({}, { locale })}
      when={when}
    />
  );
}

/** The provider refused the prompt: the conversation is full, and moves on once nothing's in the way. */
export function ContextFullReport({ agent, when }: { agent: ReportAgent; when: string }) {
  const locale = useLocale();

  return (
    <Notice
      agent={agent}
      body={m.session_background_this_conversation_is_full_ill_continue_in_a({}, { locale })}
      state="failed"
      title={m.session_background_im_out_of_room_in_this_conversation({}, { locale })}
      when={when}
    />
  );
}

/** Full, and the move to a new conversation is waiting on work still in progress. */
export function ContextBlockedReport({
  agent,
  blockers,
  when,
}: {
  agent: ReportAgent;
  blockers: readonly string[];
  when: string;
}) {
  const locale = useLocale();

  const [open, setOpen] = useState(false);
  const phrases = blockerPhrases(blockers, locale);
  const lead = phrases[0];
  return (
    <Notice
      actions={
        phrases.length > 1 ? (
          <Button
            aria-expanded={open}
            onClick={() => setOpen(value => !value)}
            size="sm"
            type="button"
            variant="secondary"
          >
            <Bell aria-hidden="true" />
            {m.session_background_see_whats_in_the_way({}, { locale })}
          </Button>
        ) : null
      }
      agent={agent}
      body={
        lead
          ? m.session_background_this_conversation_is_full_and_lead_ill_start({ lead }, { locale })
          : m.session_background_this_conversation_is_full_ill_start_a_new({}, { locale })
      }
      detail={
        open ? (
          <ul
            aria-label={m.session_background_whats_in_the_way({}, { locale })}
            className="list-disc pl-5 text-body text-fg"
          >
            {phrases.map(phrase => (
              <li key={phrase}>{phrase[0]?.toUpperCase() + phrase.slice(1)}</li>
            ))}
          </ul>
        ) : null
      }
      state="failed"
      title={m.session_background_im_out_of_room_in_this_conversation({}, { locale })}
      when={when}
    />
  );
}

/** The first thing in the new conversation: why it started, before the link back. */
export function ContextRotatedNotice({ agent, when }: { agent: ReportAgent; when: string }) {
  const locale = useLocale();

  return (
    <Notice
      agent={agent}
      body={m.session_background_this_conversation_filled_up_so_im_continuing_in({}, { locale })}
      title={m.session_background_i_started_a_new_conversation({}, { locale })}
      when={when}
    />
  );
}
