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
import { useState, type FormEvent, type ReactNode } from "react";

import { usePanelActionStatus } from "../../../hooks/use-panel-action-status";
import { usePanelBlockHost } from "../../../hooks/use-panel-block-host";
import { teamCauseText } from "../../../lib/team-run/cause";
import type { TeamAttention, TeamNav } from "../../../lib/team-run/types";
import type { PanelAction } from "../../../types";
import { PanelActionButton, PanelActionNote } from "../../blocks/panel-action-button";

/** Sends one line as the answer to a message. The action holds the message and the mention. */
function AnswerField({ action, title }: { action: PanelAction; title: string }) {
  const locale = useLocale();
  const { runAction, actionsDisabled } = usePanelBlockHost();
  const status = usePanelActionStatus(action.id);
  const [draft, setDraft] = useState("");
  const sending = status?.status === "running";
  const text = draft.trim();
  const field = action.fields?.[0];

  const send = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (!field || !text || sending || actionsDisabled) return;
    if (await runAction(action, { fields: { [field]: text } })) setDraft("");
  };

  return (
    <form className="flex flex-col gap-1" onSubmit={event => void send(event)}>
      <InputGroup>
        <InputGroupInput
          aria-label={m.swarm_overview_answer_to({ title }, { locale })}
          autoComplete="off"
          disabled={status?.status === "denied"}
          onChange={event => setDraft(event.target.value)}
          placeholder={m.swarm_overview_answer_placeholder({}, { locale })}
          value={draft}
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

/** What happened, and only the controls that can work now. */
export function NeedContent({ item, nav, leadRecovery }: NeedContentProps) {
  const locale = useLocale();
  const answer = item.code === "question" ? item.actions.find(action => action.fields?.[0]) : null;
  const actions = item.actions.filter(action => action !== answer);
  const detail = item.cause ? teamCauseText(item.cause, locale) : item.detail;
  const { sessionId } = item;
  const { openSession, openLimits } = nav;
  const canOpen = Boolean(sessionId && openSession && !leadRecovery);
  const canRaise = item.code === "limit" && Boolean(openLimits);
  return (
    <div className="flex min-w-0 flex-col gap-2.5">
      {detail ? (
        <p className="m-0 text-meta wrap-anywhere text-muted-foreground">{detail}</p>
      ) : null}
      {item.cause?.detail ? (
        <Disclosure label={m.swarm_overview_details({}, { locale })}>
          <p className="m-0 text-meta wrap-anywhere whitespace-pre-wrap text-muted-foreground">
            {item.cause.detail}
          </p>
        </Disclosure>
      ) : null}
      {answer ? <AnswerField action={answer} title={item.title} /> : null}
      {canOpen || canRaise || leadRecovery || actions.length > 0 ? (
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
          {actions.map(action => (
            <PanelActionButton action={action} key={action.id} size="sm" />
          ))}
          {leadRecovery}
          {canRaise ? (
            <Button onClick={openLimits} size="sm" type="button" variant="primary">
              {m.swarm_overview_raise_limit({}, { locale })}
            </Button>
          ) : null}
        </div>
      ) : null}
    </div>
  );
}
