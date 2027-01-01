import * as m from "@compozy/i18n/messages/mobile_list";
import { useLocale } from "@compozy/i18n/react";
import { useState } from "react";
import { Pressable, ScrollView, useWindowDimensions, View } from "react-native";

import { Text } from "@/components/ui";
import { SessionAgentFace, useAgentName } from "@/features/agents/session-agent-face";

import { stripTileWidth } from "./session-agent-rows";
import { agentFaceState, rowView } from "./session-row-model";
import { AttentionCount, type SessionRowProps } from "./session-row";
import type { ListedSession } from "./session-threads";

export interface SessionAgentStripProps extends Pick<SessionRowProps, "now" | "onOpen" | "onMenu"> {
  rows: readonly ListedSession[];
}

/** The always-on agents of a section as faces with names. A press opens the session of the agent. */
export function SessionAgentStrip({ rows, ...props }: SessionAgentStripProps) {
  const locale = useLocale();
  const { width: windowWidth } = useWindowDimensions();
  // The list fills the window on a phone. A narrower one corrects the first width.
  const [measured, setMeasured] = useState<number | null>(null);
  const width = stripTileWidth(rows.length, measured ?? windowWidth);
  return (
    <ScrollView
      horizontal
      onLayout={({ nativeEvent }) => setMeasured(nativeEvent.layout.width)}
      showsHorizontalScrollIndicator={false}
      accessibilityLabel={m.mobile_list_always_on_agents({}, { locale })}
      contentContainerClassName="gap-1 px-2.5 pb-2 pt-1"
    >
      {/* react-doctor-disable-next-line react-doctor/rn-no-scrollview-mapped-list -- One face for each always-on agent of one section. */}
      {rows.map(row => (
        <AgentTile key={row.key} row={row} width={width} {...props} />
      ))}
    </ScrollView>
  );
}

function AgentTile({
  row,
  width,
  now,
  onOpen,
  onMenu,
}: Omit<SessionAgentStripProps, "rows"> & { row: ListedSession; width: number }) {
  const locale = useLocale();
  const { ref, session, staleLabel } = row;
  const agentName = useAgentName({ ...ref, agentName: session.agent_name });
  const view = rowView(row, { child: false, branch: null, now, locale, agentName });
  const live = staleLabel === null;
  return (
    <Pressable
      className="items-center gap-1 rounded-lg px-1 py-1.5 active:bg-surface-2"
      style={{ width }}
      accessibilityRole="button"
      accessibilityLabel={view.accessibilityLabel}
      onPress={() => onOpen?.(row)}
      onLongPress={onMenu && (() => onMenu(row))}
    >
      <View className={live ? undefined : "opacity-60"}>
        <SessionAgentFace
          computerId={ref.computerId}
          workspaceId={ref.workspaceId}
          agentName={session.agent_name}
          size={44}
          state={agentFaceState(row)}
          decorative
        />
        {view.attentionCount > 0 && (
          <View className="absolute -right-1.5 -top-1 rounded-pill border-2 border-background">
            <AttentionCount count={view.attentionCount} />
          </View>
        )}
      </View>
      <Text
        variant="caption"
        tone={live ? "default" : "muted"}
        numberOfLines={1}
        className="max-w-full text-center"
      >
        {view.title}
      </Text>
    </Pressable>
  );
}
