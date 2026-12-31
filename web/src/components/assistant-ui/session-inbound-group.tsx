import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/web_chat";
import { useLocale } from "@compozy/i18n/react";
import { useAuiState } from "@assistant-ui/react";
import { createStoreLogic } from "@xstate/store";
import { useSelector } from "@xstate/store-react";
import { createContext, use, useState, type ReactNode } from "react";

import { TranscriptDisclosure } from "@compozy/ui";
import { useSessionLabel } from "@/systems/session/components/session-messages/use-session-label";
import {
  AgentMessageIndexContext,
  AgentMessagesDrawerContext,
} from "@/systems/session/contexts/agent-messages-context-value";
import {
  SessionMessageJumpContext,
  type SessionMessageJump,
} from "@/systems/session/contexts/session-message-jump-context-value";
import { TranscriptDisclosuresContext } from "@/systems/session/contexts/transcript-disclosures-context-value";
import { useSessionRuntimeRenderContext } from "@/systems/session/hooks/use-session-runtime-render-context";
import {
  transcriptRowKey,
  type AgentMessageIndex,
  type AgentMessageItem,
} from "@/systems/session/lib/agent-message-types";
import {
  sameInboundGroups,
  sessionInboundGroups,
  type GroupableMessage,
  type SessionInboundGroup,
  type SessionInboundGroupMember,
} from "@/systems/session/lib/session-message-groups";
import { sessionMessageWake } from "@/systems/session/lib/session-message-wakes";
import { createThreadStableValue } from "@/systems/session/lib/thread-stable-value";
import { toTimelineParts } from "@/systems/session/lib/timeline-message-parts";
import {
  rememberInboundGroups,
  type TranscriptDisclosures,
} from "@/systems/session/lib/transcript-disclosures";

import {
  notifyDisclosureToggled,
  useOptionalThreadScrollStore,
} from "./hooks/thread-scroll-context";
import { useRevealHold } from "./hooks/session-navigation-target-context";
import { deriveSessionRows } from "./session-timeline.logic";

/** Which inbound groups the reader opened; every group starts collapsed. */
const inboundGroupLogic = createStoreLogic({
  context: (remembered: ReadonlySet<string> | undefined): { expanded: ReadonlySet<string> } => ({
    expanded: remembered ?? new Set<string>(),
  }),
  on: {
    toggled: (context, event: { id: string }) => {
      const expanded = new Set(context.expanded);
      if (expanded.has(event.id)) expanded.delete(event.id);
      else expanded.add(event.id);
      return { expanded };
    },
    opened: (context, event: { id: string }) =>
      context.expanded.has(event.id)
        ? context
        : { expanded: new Set(context.expanded).add(event.id) },
  },
});

type InboundGroupStore = ReturnType<typeof inboundGroupLogic.createStore>;

function openInboundGroupStore(disclosures: TranscriptDisclosures | null): InboundGroupStore {
  const store = inboundGroupLogic.createStore(disclosures?.inboundGroups);
  if (disclosures) {
    store.subscribe(({ context }) => rememberInboundGroups(disclosures, context.expanded));
  }
  return store;
}

const InboundGroupMembersContext = createContext<ReadonlyMap<
  string,
  SessionInboundGroupMember
> | null>(null);
const InboundGroupStoreContext = createContext<InboundGroupStore | null>(null);

type ThreadMessageLike = GroupableMessage & { content?: unknown };

const silentByMessage = new WeakMap<object, boolean>();
const groupsByMessages = new WeakMap<object, ReadonlyMap<string, SessionInboundGroupMember>>();

// A message the transcript renders no row for: status-only assistant shells and
// synthetic wakes with no visible status. Cached per message object.
function isSilentMessage(message: ThreadMessageLike, locale: Locale): boolean {
  const cached = silentByMessage.get(message);
  if (cached !== undefined) return cached;
  const silent =
    message.role !== "user" &&
    sessionMessageWake(message.metadata, locale) === null &&
    (message.role !== "assistant" ||
      deriveSessionRows(toTimelineParts(message), {}, locale).length === 0);
  silentByMessage.set(message, silent);
  return silent;
}

const EMPTY_INBOUND_GROUPS: ReadonlyMap<string, SessionInboundGroupMember> = new Map();
// Every row reads this lookup, so a delta that changes no group keeps the same one.
const stableGroups =
  createThreadStableValue<ReadonlyMap<string, SessionInboundGroupMember>>(sameInboundGroups);

function inboundGroupMembers(messages: readonly ThreadMessageLike[], locale: Locale) {
  const cached = groupsByMessages.get(messages);
  if (cached) return cached;
  const raw = sessionInboundGroups(messages, message => isSilentMessage(message, locale));
  const members = raw.size === 0 ? EMPTY_INBOUND_GROUPS : stableGroups(messages, raw);
  groupsByMessages.set(messages, members);
  return members;
}

function hiddenItemForMessage(
  index: AgentMessageIndex,
  threadMessageId: string
): AgentMessageItem | null {
  const topKey = transcriptRowKey(threadMessageId, null);
  const rowPrefix = `[${JSON.stringify(threadMessageId)},`;
  for (const item of index.itemByKey.values()) {
    if (!index.markOfItem.has(item.key)) continue;
    if (item.row === topKey || item.row.startsWith(rowPrefix)) return item;
  }
  return null;
}

/**
 * Groups consecutive inbound session messages per sender (#760) and owns the
 * in-transcript jump: a jump to a member hidden in a collapsed group opens the
 * group first, then scrolls; when agent message marks are active, inbound
 * grouping stays off and jumps to hidden messages open the drawer.
 */
export function SessionInboundGroupsProvider({
  onJump,
  children,
}: {
  onJump?: (threadMessageId: string) => void;
  children: ReactNode;
}) {
  const locale = useLocale();
  const disclosures = use(TranscriptDisclosuresContext);
  const drawer = use(AgentMessagesDrawerContext);
  const agentMessages = use(AgentMessageIndexContext);
  const marksActive = drawer !== null && agentMessages !== null;
  const [store] = useState(() => openInboundGroupStore(disclosures));
  // Read the same snapshot as MessageById. The readonly thread publishes new
  // props in an effect. Grouping the incoming props earlier hides the previous
  // card for a commit before its replacement is available.
  const members = useAuiState(state =>
    marksActive ? EMPTY_INBOUND_GROUPS : inboundGroupMembers(state.thread.messages, locale)
  );
  const jump: SessionMessageJump | null =
    onJump || marksActive
      ? threadMessageId => {
          if (marksActive) {
            const hiddenItem = hiddenItemForMessage(agentMessages, threadMessageId);
            if (hiddenItem) {
              drawer.trigger.messagesShown({ itemKey: hiddenItem.key, ring: true });
              return;
            }
          }
          if (!onJump) return;
          const member = members.get(threadMessageId);
          if (member && !member.latest) store.trigger.opened({ id: member.group.id });
          onJump(threadMessageId);
        }
      : null;
  return (
    <InboundGroupStoreContext value={store}>
      <InboundGroupMembersContext value={members}>
        <SessionMessageJumpContext value={jump}>{children}</SessionMessageJumpContext>
      </InboundGroupMembersContext>
    </InboundGroupStoreContext>
  );
}

function InboundGroupToggle({
  group,
  expanded,
  onToggle,
}: {
  group: SessionInboundGroup;
  expanded: boolean;
  onToggle: () => void;
}) {
  const locale = useLocale();

  const context = useSessionRuntimeRenderContext();
  const sender = useSessionLabel({
    sessionId: group.sender.sessionId,
    workspaceId: group.sender.workspaceId,
    currentWorkspaceId: context?.workspaceId ?? "",
    agentName: group.sender.agentName,
    titleAtSend: group.sender.titleAtSend,
    profileId: group.sender.profileId,
    address: group.sender,
  });
  const count = (group.memberIds.length === 1 ? m.web_chat_message_one : m.web_chat_message_many)(
    { count: group.memberIds.length.toLocaleString(locale) },
    { locale }
  );
  const label = sender.pending
    ? count
    : `${sender.title ?? m.web_chat_a_deleted_session({}, { locale })} · ${count}`;
  return (
    <div className="flex min-w-0 pt-1">
      <TranscriptDisclosure
        variant="turn"
        icon={null}
        expanded={expanded}
        onToggle={onToggle}
        label={label}
        aria-label={
          expanded
            ? m.web_chat_label_showing_all({ label }, { locale })
            : m.web_chat_label_showing_the_latest({ label }, { locale })
        }
        data-testid="session-inbound-group-toggle"
        data-count={group.memberIds.length}
        className="max-w-full"
      />
    </div>
  );
}

function InboundGroupMemberSlot({
  member,
  store,
  messageId,
  children,
}: {
  member: SessionInboundGroupMember;
  store: InboundGroupStore;
  messageId: string;
  children: ReactNode;
}) {
  const { group, latest } = member;
  const scrollStore = useOptionalThreadScrollStore();
  const byReader = useSelector(store, state => state.context.expanded.has(group.id));
  const hold = useRevealHold(`inbound-group:${group.id}`, reveal =>
    group.memberIds.includes(reveal.messageId)
  );
  const expanded = byReader || hold.held;
  if (!expanded && !latest) return null;
  // The toggle heads what is visible: the latest card while collapsed, the first one when open.
  const heads = expanded ? messageId === group.id : latest;
  const toggle = () => {
    notifyDisclosureToggled(scrollStore);
    if (hold.held) hold.release();
    if (byReader || !hold.held) store.trigger.toggled({ id: group.id });
  };
  return (
    <div data-inbound-group={group.id} data-group-latest={latest || undefined}>
      {heads ? <InboundGroupToggle group={group} expanded={expanded} onToggle={toggle} /> : null}
      {children}
    </div>
  );
}

/** One thread row: a grouped inbound message renders through its group, every other row as is. */
export function SessionInboundGroupSlot({
  messageId,
  children,
}: {
  messageId: string;
  children: ReactNode;
}) {
  const store = use(InboundGroupStoreContext);
  const member = use(InboundGroupMembersContext)?.get(messageId);
  if (!store || !member) return children;
  return (
    <InboundGroupMemberSlot member={member} store={store} messageId={messageId}>
      {children}
    </InboundGroupMemberSlot>
  );
}
