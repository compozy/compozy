import type { AgentMessageMarkFaceSummary } from "@compozy/client-core/transcript";
import { useLocale } from "@compozy/i18n/react";
import { useMemo } from "react";
import { Pressable, View } from "react-native";

import { Text } from "@/components/ui";
import type { SessionRef } from "@/data/sessions";
import { useThemeColor } from "@/theme/use-theme-color";

import type { MarkRow } from "../transcript/transcript-rows";
import { markCountText, markFaceLabel, markLabel, markNotSentText } from "./message-words";
import { PeerFace } from "./peer-face";
import type { TalkTarget } from "./talk-target";
import { useAgentPeer, useAgentPeerNames } from "./use-agent-peer";

/** More messages than this add no dot. The number of the mark counts them. */
const MAX_DOTS = 4;

interface MarkFaceProps {
  face: AgentMessageMarkFaceSummary;
  session: SessionRef | null;
  onOpen?(target: TalkTarget): void;
}

/** One session of a mark. Each dot is a message, and a press goes to the first one. */
function MarkFace({ face, session, onOpen }: MarkFaceProps) {
  const locale = useLocale();
  const textColor = useThemeColor("muted-foreground");
  const { name, agent, ink } = useAgentPeer(face.peer, session);
  const dots = Math.min(MAX_DOTS, Math.max(1, face.count));
  return (
    <Pressable
      className="h-11 w-8 items-center justify-center gap-1 active:opacity-60"
      accessibilityRole="button"
      accessibilityLabel={markFaceLabel(name, face.count, locale)}
      disabled={!onOpen}
      onPress={() => onOpen?.({ itemKey: face.firstItemKey, ring: true })}
    >
      <PeerFace agent={agent} size={20} />
      <View className="h-0.75 flex-row items-center gap-0.5">
        {Array.from({ length: dots }, (_, index) => (
          <View
            key={index}
            className="size-0.75 rounded-pill"
            style={{ backgroundColor: ink ?? textColor }}
          />
        ))}
      </View>
    </Pressable>
  );
}

export interface AgentMessageMarkProps {
  row: MarkRow;
  /** The session of the transcript. Its computer knows the other sessions. */
  session: SessionRef | null;
  onOpen?(target: TalkTarget): void;
}

/** The place of a run of messages between agents. A press opens them as one conversation. */
export function AgentMessageMark({ row, session, onOpen }: AgentMessageMarkProps) {
  const locale = useLocale();
  const { summary } = row;
  const { visibleFaces, failedCount, firstItemKey } = summary;
  const peers = useMemo(() => visibleFaces.map(({ peer }) => peer), [visibleFaces]);
  const names = useAgentPeerNames(peers, session);
  const notSent = markNotSentText(failedCount, locale);
  return (
    <View className="flex-row items-center gap-1.5">
      <View className="-ml-1.5 flex-row">
        {visibleFaces.map(face => (
          <MarkFace key={face.peerKey} face={face} session={session} onOpen={onOpen} />
        ))}
      </View>
      <Pressable
        className="min-h-11 min-w-0 flex-1 flex-row items-center gap-3 active:opacity-60"
        accessibilityRole="button"
        accessibilityLabel={markLabel(names, summary, locale)}
        disabled={!onOpen}
        onPress={() => onOpen?.({ itemKey: firstItemKey, ring: false })}
      >
        <Text variant="meta" tone="muted" tabular numberOfLines={1} className="shrink">
          {markCountText(summary, locale)}
          {notSent && (
            <Text variant="meta" tone="destructive" tabular>
              {` · ${notSent}`}
            </Text>
          )}
        </Text>
        <View className="h-px min-w-4 flex-1 bg-line" />
      </Pressable>
    </View>
  );
}
