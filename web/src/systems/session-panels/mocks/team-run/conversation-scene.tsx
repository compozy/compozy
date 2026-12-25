import { useStore } from "@xstate/store-react";
import { useEffect, useEffectEvent, useState } from "react";

import { ConversationView } from "../../components/team/conversation/conversation-view";
import { PanelBlockHostContext, type PanelBlockHost } from "../../contexts/panel-block-context";
import { TeamPartsContext } from "../../contexts/team-parts-context";
import { OPERATOR } from "../../lib/team-run/activity-people";
import type { ConversationFilter } from "../../lib/team-run/conversation";
import type { PartEntry } from "../../lib/team-run/parts";
import type { TeamMessage } from "../../lib/team-run/conversation-types";
import type { TeamRun } from "../../lib/team-run/types";
import {
  teamConversationLogic,
  type ConversationState,
} from "../../stores/team-conversation-store";
import { teamPartsLogic } from "../../stores/team-parts-store";
import { conversationOf, DEFAULT_QUERY, nextQuery, type FeedPayload } from "./conversation-program";
import { FIXTURE_NAV, fixtureHost } from "./host";
import { TeamScene } from "./team-scene";

export interface ConversationSceneProps {
  run: TeamRun;
  messages: readonly TeamMessage[];
  unreadFrom?: number;
  view?: Partial<Omit<ConversationState, "filter">>;
  /** What the operator selected after the tab opened. */
  filter?: Partial<ConversationFilter>;
  parts?: Readonly<Record<string, PartEntry>>;
  draft?: string;
  width?: number;
}

/** The members that the text names. Without a name, the lead gets the message. */
function readersOf(text: string, run: TeamRun): readonly string[] {
  const names = run.members.map(({ name }) => name).filter(name => text.includes(`@${name}`));
  return names.length > 0 ? names : ["lead"];
}

/** A program that filters, searches and accepts messages. */
function ProgramConversation({
  run,
  messages: before,
  unreadFrom: unread,
  view,
  filter,
  draft,
}: Omit<ConversationSceneProps, "parts" | "width">) {
  const store = useStore(teamConversationLogic, view);
  const [messages, setMessages] = useState(before);
  const [query, setQuery] = useState(DEFAULT_QUERY);
  const receive = useEffectEvent((handler: string, payload: Record<string, unknown>) =>
    setQuery(held => nextQuery(held, handler, payload, messages))
  );
  useEffect(() => {
    const subscription = store.on("sent", ({ handler, payload }) => receive(handler, payload));
    const { view: kind, member, query: search } = filter ?? {};
    if (kind) store.trigger.viewPicked({ view: kind });
    if (member) store.trigger.memberPicked({ member });
    if (search) store.trigger.queryChanged({ query: search });
    return () => subscription.unsubscribe();
  }, [store, filter]);

  const runAction: PanelBlockHost["runAction"] = async (_action, options) => {
    const text = String(options?.fields?.text ?? "");
    const to = readersOf(text, run);
    setMessages(held => [
      ...held,
      {
        type: "message",
        number: (held.at(-1)?.number ?? 0) + 1,
        at: run.overview?.run?.to,
        from: OPERATOR,
        fromPanel: true,
        to,
        kind: "note",
        headline: text,
        body: { text, truncated: false },
        receipts: to.map(member => ({
          member,
          state: run.state === "paused" ? ("waiting_for_resume" as const) : ("waiting" as const),
        })),
        images: [],
      },
    ]);
    return true;
  };

  const held = conversationOf({ run, messages, unreadFrom: unread, query });
  const conversation =
    draft && held.composer ? { ...held, composer: { ...held.composer, text: draft } } : held;
  return (
    <PanelBlockHostContext
      value={fixtureHost({
        runAction,
        sendEvent: (handler, args = []) =>
          setQuery(now => nextQuery(now, handler, args[0] as FeedPayload, messages)),
      })}
    >
      <ConversationView
        conversation={conversation}
        nav={FIXTURE_NAV}
        ready
        run={run}
        store={store}
      />
    </PanelBlockHostContext>
  );
}

/** The Conversation tab over a fixture of the program. */
export function ConversationScene({ parts, width, ...program }: ConversationSceneProps) {
  const [notes] = useState(() => teamPartsLogic.createStore({ entries: parts ?? {} }));
  return (
    <TeamScene run={program.run} tab="messages" width={width}>
      <TeamPartsContext value={notes}>
        <ProgramConversation {...program} />
      </TeamPartsContext>
    </TeamScene>
  );
}
