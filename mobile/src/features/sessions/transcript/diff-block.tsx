import * as m from "@compozy/i18n/messages/mobile_transcript";
import { useLocale } from "@compozy/i18n/react";
import { memo, useMemo, useState } from "react";
import { Text as NativeText, View } from "react-native";

import { highlightCode, Text, useCodeScheme, type CodeLine } from "@/components/ui";
import { cn } from "@/lib/cn";

import { CodeFrame, ShowRest } from "./code-frame";
import { colorDiff, type DiffLine } from "./diff-lines";
import { formatCount } from "./messages";

/** A long diff starts cut, so one file never fills the memory of the phone. */
const PREVIEW_LINES = 60;
/** How many lines one tap adds. The lines are not virtualized. */
const MORE_LINES = 400;

const LINE_CLASS: Record<DiffLine["kind"], string> = {
  add: "bg-well",
  del: "bg-destructive-tint",
  context: "",
  gap: "py-1",
};
const SIGN: Record<DiffLine["kind"], string> = { add: "+ ", del: "- ", context: "  ", gap: "" };

/** The text of one line, with the syntax colors of its file when the language is known. */
const DiffLineText = memo(function DiffLineText({
  line,
  parts,
}: {
  line: DiffLine;
  parts: CodeLine | undefined;
}) {
  return (
    <Text
      variant="code"
      tone={line.kind === "gap" ? "subtle" : line.kind === "context" ? "secondary" : "default"}
      numberOfLines={1}
    >
      {SIGN[line.kind]}
      {parts
        ? parts.map(({ text, color }, index) =>
            color ? (
              <NativeText key={index} style={{ color }}>
                {text}
              </NativeText>
            ) : (
              text
            )
          )
        : line.text}
    </Text>
  );
});

const Lines = memo(function Lines({ path, lines }: { path: string; lines: readonly DiffLine[] }) {
  const scheme = useCodeScheme();
  const colored = useMemo(
    () => colorDiff(lines, code => highlightCode(code, path, scheme)),
    [lines, path, scheme]
  );
  return lines.map((line, index) => (
    // The lines of one diff never change order.
    <View key={index} className={cn("px-3.5", LINE_CLASS[line.kind])}>
      <DiffLineText line={line} parts={colored[index]} />
    </View>
  ));
});

export interface DiffBlockProps {
  /** It also picks the syntax colors. */
  path: string;
  lines: readonly DiffLine[];
  /** The row above the diff already shows the path. */
  bare?: boolean;
}

/** A read-only diff of one file: removed and added lines with their signs, and the text around. */
export function DiffBlock({ path, lines, bare = false }: DiffBlockProps) {
  const locale = useLocale();
  const [limit, setLimit] = useState(PREVIEW_LINES);
  const rest = lines.length - limit;
  const total = formatCount(lines.length, locale);
  const shown = useMemo(() => (rest > 0 ? lines.slice(0, limit) : lines), [lines, limit, rest]);
  return (
    <CodeFrame
      title={bare ? null : path}
      copyText={path}
      copySubject="path"
      footer={
        rest > 0 && (
          <ShowRest
            label={
              rest > MORE_LINES
                ? m.mobile_transcript_show_more_lines({ count: MORE_LINES, total }, { locale })
                : m.mobile_transcript_show_full_diff({ total }, { locale })
            }
            onPress={() => setLimit(current => current + MORE_LINES)}
          />
        )
      }
    >
      <Lines path={path} lines={shown} />
    </CodeFrame>
  );
}
