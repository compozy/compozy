import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/swarm_overview";
import {
  Button,
  Disclosure,
  InputGroup,
  InputGroupAddon,
  InputGroupButton,
  InputGroupInput,
  Spinner,
} from "@compozy/ui";
import { ArrowUp } from "@compozy/ui/icons";
import type { FormEvent, ReactNode } from "react";

import { usePanelActionStatus } from "../../../hooks/use-panel-action-status";
import { usePanelBlockHost } from "../../../hooks/use-panel-block-host";
import { usePanelDraft, usePanelDrafts } from "../../../hooks/use-panel-draft";
import { teamCauseText } from "../../../lib/team-run/cause";
import type { TeamAttention, TeamNav } from "../../../lib/team-run/types";
import { PanelActionButton, PanelActionNote } from "../../blocks/panel-action-button";

type TeamAnswer = NonNullable<TeamAttention["answer"]>;

/**
 * Sends one line as the answer to a message. The ID of the action has the swarm and the number of the
 * message, so the text of one question never shows in another one.
 */
function AnswerField({ answer, title }: { answer: TeamAnswer; title: string }) {
  const { action, field, mention } = answer;
  const locale = useLocale();
  const { runAction, actionsDisabled } = usePanelBlockHost();
  const status = usePanelActionStatus(action.id);
  const draft = usePanelDraft({ drafts: usePanelDrafts(), key: action.id, start: "" });
  const sending = status?.status === "running";
  const text = draft.text.trim();

  const send = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (!text || sending || actionsDisabled) return;
    const accepted = draft.submit();
    if (await runAction(action, { fields: { [field]: `${mention}${text}` } })) accepted();
  };

  return (
    <form className="flex flex-col gap-1" onSubmit={event => void send(event)}>
      <InputGroup>
        <InputGroupInput
          aria-label={m.swarm_overview_answer_to({ title }, { locale })}
          autoComplete="off"
          disabled={status?.status === "denied"}
          onChange={event => draft.setText(event.target.value)}
          placeholder={m.swarm_overview_answer_placeholder({}, { locale })}
          // An accepted answer closes the question, so a text of this moment would have no field.
          readOnly={sending}
          value={draft.text}
        />
        <InputGroupAddon align="inline-end">
          <InputGroupButton
            aria-label={m.swarm_overview_send_answer({}, { locale })}
            disabled={!text || sending || actionsDisabled}
            size="icon-xs"
            type="submit"
            variant={text ? "primary" : "quiet"}
          >
            {sending ? <Spinner className="size-3" /> : <ArrowUp aria-hidden="true" />}
          </InputGroupButton>
        </InputGroupAddon>
      </InputGroup>
      <PanelActionNote actionId={action.id} />
    </form>
  );
}

export interface NeedContentProps {
  item: TeamAttention;
  nav: TeamNav;
  /** The control that brings an archived lead back. It needs the session, so the container gives it. */
  leadRecovery?: ReactNode;
}

/** Only the controls that can work now. Without one, there is no row. */
function NeedActions({ item, nav, leadRecovery }: NeedContentProps) {
  const locale = useLocale();
  const { sessionId, actions } = item;
  const { openSession, openLimits } = nav;
  const canOpen = Boolean(sessionId && openSession && !leadRecovery);
  const canRaise = item.code === "limit" && Boolean(openLimits);
  if (!canOpen && !canRaise && !leadRecovery && actions.length === 0) return null;
  return (
    <div className="flex flex-wrap items-start justify-end gap-2 border-t border-line-soft pt-2.5">
      {canOpen ? (
        <Button
          onClick={() => sessionId && openSession?.(sessionId)}
          size="sm"
          type="button"
          variant="secondary"
        >
          {m.swarm_overview_open_session({}, { locale })}
        </Button>
      ) : null}
      {leadRecovery}
      {actions.map(action => (
        <PanelActionButton action={action} key={action.id} size="sm" />
      ))}
      {canRaise ? (
        <Button onClick={openLimits} size="sm" type="button" variant="primary">
          {m.swarm_overview_raise_limit({}, { locale })}
        </Button>
      ) : null}
    </div>
  );
}

/** What happened, and what the operator can do about it. */
export function NeedContent({ item, nav, leadRecovery }: NeedContentProps) {
  const locale = useLocale();
  const { answer, cause } = item;
  const detail = cause ? teamCauseText(cause, locale) : item.detail;
  return (
    <div className="flex min-w-0 flex-col gap-2.5">
      {detail ? (
        <p className="m-0 text-meta wrap-anywhere text-muted-foreground">{detail}</p>
      ) : null}
      {cause?.detail ? (
        <Disclosure label={m.swarm_overview_details({}, { locale })}>
          <p className="m-0 text-meta wrap-anywhere whitespace-pre-wrap text-muted-foreground">
            {cause.detail}
          </p>
        </Disclosure>
      ) : null}
      {answer ? <AnswerField answer={answer} title={item.title} /> : null}
      <NeedActions item={item} leadRecovery={leadRecovery} nav={nav} />
    </div>
  );
}
