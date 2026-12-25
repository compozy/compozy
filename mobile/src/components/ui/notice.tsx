import CircleAlert from "lucide-react-native/icons/circle-alert";
import type { ReactNode } from "react";
import { View } from "react-native";

import { cn } from "@/lib/cn";

import { Icon, type IconComponent } from "./icon";
import { NoticeContext } from "./notice-context";
import { Text } from "./text";
import { useAnnouncement } from "./use-announcement";

export type NoticeTone = "muted" | "destructive";

export interface NoticeProps {
  /** One or two sentences: what happened, and what the user can do. */
  text: string;
  /** The cause, or the next step, in smaller text. */
  detail?: string;
  /** `destructive` is a failure. `muted` is information. */
  tone?: NoticeTone;
  icon?: IconComponent;
  /** False for a text that is part of the screen, so nothing happened that a reader must say. */
  live?: boolean;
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

/** A message about the screen, not about one field. Screen readers announce it when it is live. */
export function Notice({
  text,
  detail,
  tone = "muted",
  icon = CircleAlert,
  live = true,
  children,
}: NoticeProps) {
  const style = TONE[tone];
  useAnnouncement(live ? [text, detail].filter(Boolean).join(" ") : null);
  return (
    <View className={cn("gap-3 rounded-xl px-3.5 py-3", style.box)}>
      <View
        className="flex-row items-start gap-2.5"
        accessible
        accessibilityRole={live ? "alert" : undefined}
        accessibilityLiveRegion={live ? "polite" : "none"}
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
