import * as list from "@compozy/i18n/messages/mobile_list";
import * as status from "@compozy/i18n/messages/session_status";
import CheckCheck from "lucide-react-native/icons/check-check";
import { useSubagentAttention } from "./use-subagent-attention";
import * as m from "@compozy/i18n/messages/mobile_transcript";
import { useLocale } from "@compozy/i18n/react";
import Bot from "lucide-react-native/icons/bot";
import { Pressable, View } from "react-native";
import Animated from "react-native-reanimated";

import {
  IconButton,
  StateGlyph,
  Text,
  type AgentFaceState,
  type StateGlyphState,
} from "@/components/ui";
import type { SessionRef } from "@/data/sessions";

import { ActivityLine, Disclosure } from "./activity-line";
import type { Message } from "./messages";
import { DETAIL_ENTER } from "./detail-enter";
import { NestedCalls } from "./tool-call-row";
import { TranscriptFace } from "./transcript-face";
import type { SubagentsRow as SubagentsRowModel, SubagentView } from "./transcript-rows";

/** More faces than this do not fit beside a label at the largest text size. */
const FACES = 4;

type KnownState = NonNullable<SubagentView["state"]>;

const FACE_STATE: Record<KnownState, AgentFaceState> = {
  working: "working",
  done: "idle",
  failed: "failed",
  stopped: "paused",
};
const GLYPH: Record<KnownState, { state: StateGlyphState; label: Message }> = {
  working: { state: "running", label: m.mobile_transcript_agent_working },
  done: { state: "done", label: m.mobile_transcript_agent_done },
  failed: { state: "failed", label: m.mobile_transcript_agent_failed },
  stopped: { state: "stopped", label: m.mobile_transcript_agent_stopped },
};

const faceState = ({ state }: SubagentView): AgentFaceState => (state ? FACE_STATE[state] : "idle");

export interface SubagentsRowProps {
  row: SubagentsRowModel;
  session: SessionRef | null;
  isOpen(key: string): boolean;
  onToggle(key: string): void;
}

/** The agents that this agent started: "2 agents running", with their faces. */
export function SubagentsRow({ row, session, isOpen, onToggle }: SubagentsRowProps) {
  const open = isOpen(row.key);
  return (
    <View>
      <ActivityLine
        icon={Bot}
        label={row.label}
        open={open}
        onToggle={() => onToggle(row.key)}
        trailing={
          <View className="flex-row gap-0.75">
            {row.agents.slice(0, FACES).map(agent => (
              <TranscriptFace
                key={agent.id}
                session={session}
                agentName={agent.agentName}
                size={18}
                state={faceState(agent)}
              />
            ))}
          </View>
        }
      />
      {open && (
        <ExpandedAgents
          key={JSON.stringify([
            session?.computerId,
            session?.workspaceId,
            session?.sessionId,
            row.key,
          ])}
          row={row}
          session={session}
          isOpen={isOpen}
          onToggle={onToggle}
        />
      )}
    </View>
  );
}

function ExpandedAgents({ row, session, isOpen, onToggle }: SubagentsRowProps) {
  const locale = useLocale();
  const { members, pending, markSeen } = useSubagentAttention(
    row.agents.some(agent => agent.delegated) ? session : null
  );
  return (
    <Animated.View entering={DETAIL_ENTER} className="border-l border-line pl-3">
      {row.agents.map(agent => {
        const key = `${row.key}:${agent.id}`;
        const member = agent.delegated ? members.get(agent.id) : undefined;
        return (
          <View key={agent.id} className="flex-row items-start">
            <View className="flex-1">
              <Subagent
                agent={agent}
                session={session}
                open={isOpen(key)}
                onToggle={() => onToggle(key)}
                acknowledged={member?.attention_acknowledged}
              />
            </View>
            {member && (member.attention_dismissible || member.attention_acknowledgeable) && (
              <IconButton
                icon={CheckCheck}
                label={list.mobile_list_mark_as_seen({}, { locale })}
                color="muted-foreground"
                disabled={pending !== null}
                onPress={() => void markSeen(member)}
              />
            )}
          </View>
        );
      })}
    </Animated.View>
  );
}

function Subagent({
  acknowledged,
  agent,
  session,
  open,
  onToggle,
}: {
  acknowledged?: boolean;
  agent: SubagentView;
  session: SessionRef | null;
  open: boolean;
  onToggle(): void;
}) {
  const locale = useLocale();
  const glyph = agent.state && GLYPH[agent.state];
  const facts = acknowledged
    ? status.session_status_answer_pending({}, { locale })
    : [agent.agentName, agent.model].filter(Boolean).join(" · ");
  const hasCalls = agent.calls.length > 0;
  const content = (
    <>
      <TranscriptFace
        session={session}
        agentName={agent.agentName}
        size={24}
        state={faceState(agent)}
      />
      <View className="flex-1">
        <Text variant="meta" numberOfLines={1}>
          {agent.title}
        </Text>
        <Text variant="caption" tone="muted" numberOfLines={1}>
          {facts}
        </Text>
      </View>
      {glyph && <StateGlyph state={glyph.state} size={14} />}
      {hasCalls && <Disclosure open={open} />}
    </>
  );
  const label = [agent.title, facts, glyph?.label({}, { locale })].filter(Boolean).join(", ");
  const layout = "min-h-11 flex-row items-center gap-2.5 py-1.5";
  return (
    <View>
      {hasCalls ? (
        <Pressable
          className={`${layout} active:opacity-60`}
          accessibilityRole="button"
          accessibilityLabel={label}
          accessibilityState={{ expanded: open }}
          onPress={onToggle}
        >
          {content}
        </Pressable>
      ) : (
        <View className={layout} accessible accessibilityLabel={label}>
          {content}
        </View>
      )}
      {open && hasCalls && <NestedCalls calls={agent.calls} />}
    </View>
  );
}
