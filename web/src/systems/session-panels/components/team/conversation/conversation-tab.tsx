import { useTeamConversation } from "../../../hooks/use-team-conversation";
import type { TeamConversation } from "../../../lib/team-run/conversation-types";
import type { TeamTabProps } from "../../../lib/team-run/types";
import { ConversationView } from "./conversation-view";

function OpenConversation({
  run,
  nav,
  focus,
  conversation,
}: Omit<TeamTabProps, "now"> & { conversation: TeamConversation }) {
  const ready = run.tabs.some(({ id, status }) => id === "messages" && status === "ready");
  const request = focus?.tab === "messages" ? focus : undefined;
  const store = useTeamConversation({ conversation, ready, focus: request });
  return (
    <ConversationView
      conversation={conversation}
      focus={request}
      nav={nav}
      ready={ready}
      run={run}
      store={store}
    />
  );
}

/** Conversation: the messages of the team, newest last. */
export function ConversationTab({ run, nav, focus }: TeamTabProps) {
  if (!run.conversation) return null;
  return <OpenConversation conversation={run.conversation} focus={focus} nav={nav} run={run} />;
}
