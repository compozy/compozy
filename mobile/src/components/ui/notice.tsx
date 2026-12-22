import CircleAlert from "lucide-react-native/icons/circle-alert";
import { createContext, type ReactNode } from "react";
import { View } from "react-native";

import { cn } from "@/lib/cn";

import { Icon, type IconComponent } from "./icon";
import { Text } from "./text";

/** True inside a notice, whose fill hides the plain fill of a secondary button. */
export const NoticeContext = createContext(false);

export type NoticeTone = "muted" | "destructive";

export interface NoticeProps {
  /** One or two sentences: what happened, and what the user can do. */
  text: string;
  /** The cause, or the next step, in smaller text. */
  detail?: string;
  /** `destructive` is a failure. `muted` is information. */
  tone?: NoticeTone;
  icon?: IconComponent;
  /** Actions under the text. */
  children?: ReactNode;
}

const TONE = {
  muted: { box: "bg-surface-2", icon: "muted-foreground", text: "default", detail: "muted" },
  destructive: {
    box: "bg-destructive-tint",
    icon: "destructive",
    text: "destructive",
    detail: "destructive",
  },
} as const;

/** A message about the screen, not about one field. Screen readers announce it. */
export function Notice({
  text,
  detail,
  tone = "muted",
  icon = CircleAlert,
  children,
}: NoticeProps) {
  const style = TONE[tone];
  return (
    <View className={cn("gap-3 rounded-xl px-3.5 py-3", style.box)}>
      <View
        className="flex-row items-start gap-2.5"
        accessible
        accessibilityRole="alert"
        accessibilityLiveRegion="polite"
      >
        <View className="pt-0.75">
          <Icon icon={icon} size={16} color={style.icon} />
        </View>
        <View className="flex-1 gap-0.5">
          <Text variant="callout" tone={style.text}>
            {text}
          </Text>
          {detail && (
            <Text variant="meta" tone={style.detail}>
              {detail}
            </Text>
          )}
        </View>
      </View>
      <NoticeContext value={true}>{children}</NoticeContext>
    </View>
  );
}
