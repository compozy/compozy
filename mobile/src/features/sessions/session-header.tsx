import * as m from "@compozy/i18n/messages/mobile_session";
import { useLocale } from "@compozy/i18n/react";
import ChevronLeft from "lucide-react-native/icons/chevron-left";
import { Pressable, View } from "react-native";
import { useSafeAreaInsets } from "react-native-safe-area-context";

import { IconButton, StateGlyph, Text } from "@/components/ui";
import type { SessionRef } from "@/data/sessions";
import { SessionAgentFace } from "@/features/agents/session-agent-face";

import { faceState } from "./list/session-row-model";
import { SessionHeaderMenu, type SessionHeaderMenuProps } from "./session-header-menu";
import type { SessionSignal } from "./session-status";

/** The bar keeps its height, so its text grows less than the text of the conversation. */
const MAX_SCALE = 1.4;

export interface SessionHeaderProps {
  session: SessionRef;
  title: string;
  agentName: string | null;
  /** Null before the session loads, and when the computer does not answer. */
  status: SessionSignal | null;
  projectName: string | null;
  computerName: string;
  onBack(): void;
  /** Absent while there is no session to act on. */
  menu?: SessionHeaderMenuProps;
}

/** The bar of an open session: the agent, the title, and the state with its place. */
export function SessionHeader({
  session,
  title,
  agentName,
  status,
  projectName,
  computerName,
  onBack,
  menu,
}: SessionHeaderProps) {
  const locale = useLocale();
  const insets = useSafeAreaInsets();
  const place = [projectName, computerName].filter(Boolean).join(" · ");
  const failed = status?.glyph === "failed";
  const loud = failed || status?.needsYou;
  return (
    <View className="border-b border-line-soft bg-background" style={{ paddingTop: insets.top }}>
      <View className="min-h-13 flex-row items-center gap-2.25 pb-2.5 pl-1.5 pr-3 pt-1">
        <IconButton
          icon={ChevronLeft}
          label={m.mobile_session_back({}, { locale })}
          onPress={onBack}
        />
        <SessionAgentFace
          computerId={session.computerId}
          workspaceId={session.workspaceId}
          agentName={agentName ?? "agent"}
          size={32}
          state={status ? faceState(status.glyph) : "unknown"}
          decorative
        />
        <Pressable
          className="min-w-0 flex-1 active:opacity-70"
          accessibilityRole="header"
          accessibilityHint={menu && m.mobile_session_details_hint({}, { locale })}
          disabled={!menu}
          onPress={menu?.onOpenDetails}
          accessibilityLabel={[title, status?.label, projectName, computerName, agentName]
            .filter(Boolean)
            .join(", ")}
        >
          <Text
            variant="item"
            weight="semibold"
            tone="strong"
            numberOfLines={1}
            maxFontSizeMultiplier={MAX_SCALE}
          >
            {title}
          </Text>
          <View className="flex-row items-center gap-1.5">
            {status && <StateGlyph state={status.glyph} size={11} />}
            {/* One line that ends early: the computer goes first, and the state stays. */}
            <Text
              variant="caption"
              tone="muted"
              numberOfLines={1}
              className="min-w-0 flex-1"
              maxFontSizeMultiplier={MAX_SCALE}
            >
              {status && (
                <Text
                  variant="caption"
                  weight={loud ? "medium" : "normal"}
                  tone={failed ? "destructive" : loud ? "attn" : "muted"}
                  maxFontSizeMultiplier={MAX_SCALE}
                >
                  {status.label}
                </Text>
              )}
              {status ? ` · ${place}` : place}
            </Text>
          </View>
        </Pressable>
        {menu && <SessionHeaderMenu {...menu} />}
      </View>
    </View>
  );
}
