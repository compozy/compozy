import * as sideMessages from "@compozy/i18n/messages/composer_states";
import { useLocale } from "@compozy/i18n/react";
import type { ReactNode } from "react";

import { Button, HelpTip } from "@compozy/ui";
import { RotateCcw } from "@compozy/ui/icons";

import { usePrefersReducedMotion } from "@/components/assistant-ui/hooks/use-prefers-reduced-motion";
import {
  SessionSentMessage,
  type SessionSentAttachment,
} from "@/components/assistant-ui/session-sent-message";
import { ThreadContentRail } from "@/components/assistant-ui/session-thread-content-rail";
import { SESSION_THREAD_CONTENT_INSET_DEFAULT } from "@/components/assistant-ui/session-thread-content-rail-constants";
import type { ComputerId } from "@/lib/computer-scope";
import { AgentMark } from "@/systems/agent/components/agent-mark";
import { humanizeAgentSlug } from "@compozy/client-core/identity";
import { agentIdentityOf } from "@/systems/agent/lib/agent-identity";
import type { AgentPayload } from "@/systems/agent/types";
import { ProviderLogo } from "@/systems/settings/components/provider-logo";

import { NO_STATUS_SESSION } from "../../lib/session-working-status";
import { SessionThinkingRow } from "../session-thinking-row";
import { SessionSideQuestionNotice } from "./session-side-question-notice";

/** What the draft hero names: the agent the draft opens with and the runtime it will run on. */
export interface SessionSideDraftHero {
  agentName: string;
  agent: AgentPayload | undefined;
  provider: string;
  modelLabel: string;
  /** The draft starts from a quote of the main transcript (S6). */
  quoted: boolean;
}

/** The question a draft sent, while its side chat opens or after the open failed. */
export interface SessionSideDraftQuestion {
  message: string;
  attachments: readonly SessionSentAttachment[];
  error: string | null;
  workspaceId: string;
  /** The source session: the files were saved under it. */
  sessionId: string;
  computerId?: ComputerId;
}

/** What the side chat panel body shows (`_uiux.md` S2–S4). */
export type SessionSidePanelBodyState =
  /** A draft: its hero, or the question it sent, above its composer. */
  | {
      kind: "draft";
      hero: SessionSideDraftHero;
      question: SessionSideDraftQuestion | null;
      onRetry: () => void;
      /** Puts a failed question back in the composer. */
      onEdit: () => void;
      readOnly: boolean;
      composer: ReactNode;
    }
  /** No draft and no open side chat. */
  | { kind: "empty"; readOnly: boolean; onNew: () => void }
  /** The side chat or its list could not be read. */
  | { kind: "unavailable"; onRetry: () => void }
  /** The side chat's own interactive transcript and composer, or a subagent drill-in. */
  | { kind: "thread"; thread: ReactNode; stopped?: boolean };

/** The side chat panel's body. Pure: the drawer host decides the state and binds the thread. */
export function SessionSidePanelBody({ state }: { state: SessionSidePanelBodyState }) {
  const locale = useLocale();

  switch (state.kind) {
    case "draft":
      return (
        <div className="flex min-h-0 flex-1 flex-col" data-testid="side-chat-draft">
          <SessionSideDraftBody state={state} />
          {state.composer}
        </div>
      );
    case "empty":
      return (
        <div
          className="flex flex-1 flex-col items-center justify-center gap-3 px-6 text-center"
          data-testid="side-chat-empty"
        >
          <p className="text-body font-medium text-fg-strong">
            {sideMessages.composer_states_side_no_open_side_chats({}, { locale })}
          </p>
          {state.readOnly ? null : (
            <Button onClick={state.onNew} size="sm" type="button" variant="secondary">
              {sideMessages.composer_states_new_side_chat({}, { locale })}
            </Button>
          )}
        </div>
      );
    case "unavailable":
      return (
        <div className="flex flex-col items-start gap-2 p-4" role="alert">
          <p className="text-small-body text-muted-foreground">
            {sideMessages.composer_states_side_list_failed({}, { locale })}
          </p>
          <Button onClick={state.onRetry} size="sm" type="button" variant="ghost">
            {sideMessages.composer_states_side_retry({}, { locale })}
          </Button>
        </div>
      );
    case "thread":
      return (
        <div className="flex min-h-0 flex-1 flex-col" data-testid="side-chat-thread">
          {state.stopped ? (
            <p className="px-4 pt-3 text-small-body text-muted-foreground" role="status">
              {sideMessages.composer_states_side_stopped_note({}, { locale })}
            </p>
          ) : null}
          {state.thread}
        </div>
      );
  }
}

type DraftBodyState = Extract<SessionSidePanelBodyState, { kind: "draft" }>;

/**
 * The draft before its side chat exists. A sent question reads as in the side chat that replaces
 * the draft: the same message, the same status line, the same composer below.
 */
function SessionSideDraftBody({ state }: { state: DraftBodyState }) {
  const reducedMotion = usePrefersReducedMotion();
  const { hero, question } = state;
  if (!question) return <SessionSideDraftHeroView hero={hero} />;
  return (
    <>
      <div className="min-h-0 min-w-0 flex-1 overflow-y-auto" data-testid="side-chat-sent">
        <ThreadContentRail inset={SESSION_THREAD_CONTENT_INSET_DEFAULT}>
          <SessionSentMessage
            attachments={question.attachments}
            computerId={question.computerId}
            notice={
              question.error === null ? null : (
                <SessionSideQuestionNotice
                  actions={
                    state.readOnly ? null : (
                      <FailedQuestionActions onEdit={state.onEdit} onRetry={state.onRetry} />
                    )
                  }
                  message={question.error}
                />
              )
            }
            sessionId={question.sessionId}
            text={question.message}
            workspaceId={question.workspaceId}
          />
        </ThreadContentRail>
      </div>
      {question.error === null ? (
        <ThreadContentRail inset={SESSION_THREAD_CONTENT_INSET_DEFAULT}>
          <SessionThinkingRow
            lastTurn={null}
            reducedMotion={reducedMotion}
            running
            session={NO_STATUS_SESSION}
            thinking
          />
        </ThreadContentRail>
      ) : null}
    </>
  );
}

function FailedQuestionActions({ onEdit, onRetry }: { onEdit: () => void; onRetry: () => void }) {
  const locale = useLocale();

  return (
    <>
      <Button data-testid="side-chat-edit" onClick={onEdit} size="sm" type="button" variant="ghost">
        {sideMessages.composer_states_side_edit_question({}, { locale })}
      </Button>
      <Button
        data-testid="side-chat-retry"
        onClick={onRetry}
        size="sm"
        type="button"
        variant="outline"
      >
        <RotateCcw aria-hidden="true" data-icon="inline-start" />
        {sideMessages.composer_states_side_retry({}, { locale })}
      </Button>
    </>
  );
}

/** The empty draft: who will answer and on what, above the composer (approved proto). */
function SessionSideDraftHeroView({ hero }: { hero: SessionSideDraftHero }) {
  const locale = useLocale();

  const identity = hero.agent ? agentIdentityOf(hero.agent) : null;
  const label = identity?.label ?? humanizeAgentSlug(hero.agentName);
  return (
    <div
      className="flex min-h-0 flex-1 flex-col items-center justify-center gap-3 px-6 py-8 text-center"
      data-testid="side-chat-draft-empty"
    >
      {identity ? (
        <AgentMark
          aria-hidden="true"
          appearance={identity.appearance}
          label={label}
          quietIdle
          size={28}
          state="idle"
        />
      ) : null}
      <div className="flex max-w-full flex-col items-center gap-1.5">
        <div className="flex items-center gap-1">
          <p className="text-heading font-medium text-fg-strong">
            {hero.quoted
              ? sideMessages.composer_states_side_ask_about_selection({}, { locale })
              : sideMessages.composer_states_new_side_chat({}, { locale })}
          </p>
          <HelpTip label={sideMessages.composer_states_side_draft_hint({}, { locale })}>
            {sideMessages.composer_states_side_draft_hint({}, { locale })}
          </HelpTip>
        </div>
        <p className="flex max-w-full items-center gap-2 text-small-body text-muted-foreground">
          <span className="truncate">{label}</span>
          {hero.provider ? (
            <>
              <span aria-hidden="true">·</span>
              <ProviderLogo className="size-3.5 shrink-0" provider={hero.provider} />
              <span className="truncate">{hero.modelLabel}</span>
            </>
          ) : null}
        </p>
      </div>
    </div>
  );
}
