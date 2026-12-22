import * as m from "@compozy/i18n/messages/mobile_transcript";
import { useLocale } from "@compozy/i18n/react";
import Brain from "lucide-react-native/icons/brain";
import { View } from "react-native";
import Animated from "react-native-reanimated";

import { Markdown } from "@/components/ui";

import { ActivityLine } from "./activity-line";
import { DETAIL_ENTER } from "./tool-call-row";

export interface ThoughtRowProps {
  text: string;
  active: boolean;
  open: boolean;
  onToggle(): void;
}

/** What the agent thought. It stays behind one line until the user opens it. */
export function Thought({ text, active, open, onToggle }: ThoughtRowProps) {
  const locale = useLocale();
  return (
    <View>
      <ActivityLine
        icon={Brain}
        live={active}
        label={
          active
            ? m.mobile_transcript_thinking({}, { locale })
            : m.mobile_transcript_thought({}, { locale })
        }
        open={open}
        onToggle={onToggle}
      />
      {open && (
        <Animated.View entering={DETAIL_ENTER} className="border-l border-line pb-1 pl-3">
          <View className="opacity-75">
            <Markdown>{text}</Markdown>
          </View>
        </Animated.View>
      )}
    </View>
  );
}
