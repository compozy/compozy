import Check from "lucide-react-native/icons/check";
import Copy from "lucide-react-native/icons/copy";
import type { ReactNode } from "react";
import { Pressable, ScrollView, View } from "react-native";

import { Icon, Text } from "@/components/ui";

import { useCopy, type CopySubject } from "./copy-text";

/** The content is at least as wide as the frame, so the color of a line reaches both edges. */
const CONTENT = { minWidth: "100%", flexDirection: "column", paddingVertical: 10 } as const;

export function CopyButton({ text, subject }: { text: string; subject: CopySubject }) {
  const { copied, label, copy } = useCopy(text, subject);
  return (
    <Pressable
      className="size-11 items-center justify-center active:opacity-60"
      accessibilityRole="button"
      accessibilityLabel={label}
      onPress={copy}
    >
      <Icon
        icon={copied ? Check : Copy}
        size={14}
        color={copied ? "success" : "muted-foreground"}
      />
    </Pressable>
  );
}

export interface CodeFrameProps {
  /** A path or a short name. Null draws the lines without a head. */
  title: string | null;
  /** What the copy button takes. It can hold more than the frame shows. */
  copyText: string;
  copySubject: CopySubject;
  children: ReactNode;
  /** A way to the rest of a text that the frame cut. */
  footer?: ReactNode;
}

/** The frame of an output or a diff: its name, a copy button, and lines that scroll sideways. */
export function CodeFrame({ title, copyText, copySubject, children, footer }: CodeFrameProps) {
  return (
    <View className="overflow-hidden rounded-lg bg-code-bg">
      {title !== null && (
        <View className="-mb-3 min-h-11 flex-row items-center justify-between pl-3.5">
          <Text
            variant="mono"
            tone="muted"
            numberOfLines={1}
            ellipsizeMode="head"
            className="shrink py-1"
          >
            {title}
          </Text>
          <CopyButton text={copyText} subject={copySubject} />
        </View>
      )}
      <ScrollView horizontal showsHorizontalScrollIndicator={false} contentContainerStyle={CONTENT}>
        {children}
      </ScrollView>
      {footer}
    </View>
  );
}

/** Opens the rest of a cut text, inside its frame. */
export function ShowRest({ label, onPress }: { label: string; onPress(): void }) {
  return (
    <Pressable
      className="min-h-11 justify-center border-t border-line-soft px-3.5 active:opacity-60"
      accessibilityRole="button"
      onPress={onPress}
    >
      <Text variant="meta" weight="medium">
        {label}
      </Text>
    </Pressable>
  );
}
