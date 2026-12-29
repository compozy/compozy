import * as m from "@compozy/i18n/messages/mobile_ui";
import { useLocale } from "@compozy/i18n/react";
import * as Clipboard from "expo-clipboard";
import Check from "lucide-react-native/icons/check";
import CircleAlert from "lucide-react-native/icons/circle-alert";
import Copy from "lucide-react-native/icons/copy";
import { memo, useEffect, useState } from "react";
import { AccessibilityInfo, Text as NativeText, Pressable, ScrollView, View } from "react-native";

import { cn } from "@/lib/cn";

import type { CodeLine, CodePart } from "./code-highlight";
import { Icon } from "./icon";
import { Text } from "./text";
import { useCodeLines } from "./use-code-lines";

export { MONO_FONT } from "@/theme/fonts";

/** How long the result stays after a copy. */
const RESULT_MS = 1600;

const COPY_STATE = {
  ready: { icon: Copy, color: "muted-foreground", label: m.mobile_ui_copy_code },
  copied: { icon: Check, color: "success", label: m.mobile_ui_copied },
  failed: { icon: CircleAlert, color: "destructive", label: m.mobile_ui_couldnt_copy_code },
} as const;

function CopyButton({ code }: { code: string }) {
  const locale = useLocale();
  const [state, setState] = useState<keyof typeof COPY_STATE>("ready");
  const { icon, color, label } = COPY_STATE[state];

  useEffect(() => {
    if (state === "ready") return;
    const timer = setTimeout(() => setState("ready"), RESULT_MS);
    return () => clearTimeout(timer);
  }, [state]);

  const copy = async () => {
    // The clipboard answers false when the system refused the text.
    const done = await Clipboard.setStringAsync(code).catch(() => false);
    const result = done ? m.mobile_ui_code_copied : m.mobile_ui_couldnt_copy_code;
    AccessibilityInfo.announceForAccessibility(result({}, { locale }));
    setState(done ? "copied" : "failed");
  };

  return (
    <Pressable
      accessibilityRole="button"
      accessibilityLabel={label({}, { locale })}
      onPress={() => void copy()}
      className="size-11 items-center justify-center active:opacity-60"
    >
      <Icon icon={icon} size={14} color={color} />
    </Pressable>
  );
}

/** Joins the lines again, with one run for neighbors of the same color: fewer native text nodes. */
function toRuns(lines: readonly CodeLine[]): CodePart[] {
  const runs: CodePart[] = [];
  lines.forEach((line, index) => {
    if (index > 0) {
      const last = runs.at(-1);
      if (last) last.text += "\n";
      else runs.push({ text: "\n" });
    }
    for (const part of line) {
      const last = runs.at(-1);
      if (last && last.color === part.color) last.text += part.text;
      else runs.push({ ...part });
    }
  });
  return runs;
}

/** Memoized, so the colored part does not render again while plain text arrives after it. */
const ColoredCode = memo(function ColoredCode({ lines }: { lines: readonly CodeLine[] }) {
  return toRuns(lines).map(({ text, color }, index) =>
    color ? (
      <NativeText key={index} style={{ color }}>
        {text}
      </NativeText>
    ) : (
      text
    )
  );
});

export interface CodeBlockProps {
  code: string;
  /**
   * Language or file name shown above the code. It also picks the syntax colors: a name that
   * `highlightCode` does not know leaves the code plain.
   */
  language?: string;
  /** Wraps long lines. For code that a person must read in full before a decision. */
  wrap?: boolean;
  className?: string;
}

/**
 * Preformatted code with a copy button. Long lines scroll sideways, so commands keep their exact
 * shape, or they wrap with `wrap`. The text is selectable for copy.
 */
export function CodeBlock({ code, language, wrap = false, className }: CodeBlockProps) {
  const text = code.replace(/\n$/, "");
  const { lines, rest } = useCodeLines(text, language);
  const content = (
    <Text variant="code" selectable>
      <ColoredCode lines={lines} />
      {rest}
    </Text>
  );
  const body = wrap ? (
    <View className={cn("px-3.5 py-3", !language && "min-w-0 flex-1")}>{content}</View>
  ) : (
    <ScrollView
      horizontal
      showsHorizontalScrollIndicator={false}
      className={language ? undefined : "flex-1"}
      contentContainerClassName="px-3.5 py-3"
    >
      {content}
    </ScrollView>
  );

  if (!language) {
    return (
      <View className={cn("flex-row items-start overflow-hidden rounded-lg bg-code-bg", className)}>
        {body}
        <CopyButton code={text} />
      </View>
    );
  }
  return (
    <View className={cn("overflow-hidden rounded-lg bg-code-bg", className)}>
      <View className="-mb-2 flex-row items-center justify-between pl-3.5">
        <Text variant="mono" tone="muted" numberOfLines={1} className="shrink">
          {language}
        </Text>
        <CopyButton code={text} />
      </View>
      {body}
    </View>
  );
}
