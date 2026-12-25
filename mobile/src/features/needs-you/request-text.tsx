import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_needs_you";
import { useLocale } from "@compozy/i18n/react";
import { Fragment, useState } from "react";
import { Pressable, Text as NativeText, useWindowDimensions, View } from "react-native";

import {
  DiffStat,
  highlightCode,
  Text,
  useCodeScheme,
  type CodeLine,
  type TextTone,
} from "@/components/ui";
import { cn } from "@/lib/cn";
import { pluralForm } from "@/lib/plural";

import type { DiffLine, DiffLineKind } from "./line-diff";
import { changeSummary, wrappedLineCount, type PermissionSubject } from "./permission-request";

const MAX_TEXT_LINES = 8;
const MAX_CHANGE_LINES = 10;

/** `--text-code-block`, which the request text uses, and the width of a character in it. */
const TEXT_SIZE = 14;
const CHARACTER_EM = 0.6;
/** Space beside the text: the screen, the card, and the block padding on both sides. */
const SIDE_SPACE = 2 * (14 + 17 + 13);

/** The dark card is lighter than the page, so its code block uses the darkest surface. */
const BLOCK = "rounded-lg bg-code-bg dark:bg-sunken";

type CodeScheme = ReturnType<typeof useCodeScheme>;

const textOf = (line: CodeLine) => line.map(part => part.text).join("");

/**
 * The colors of some lines, one entry for each line. Null for a line whose colored parts are not
 * its exact text: nobody may allow a text that differs from the request.
 */
function lineColors(
  lines: readonly string[],
  language: string,
  scheme: CodeScheme
): (CodeLine | null)[] {
  const colored = highlightCode(lines.join("\n"), language, scheme);
  return lines.map((text, index) => {
    const line = colored[index];
    return line && textOf(line) === text ? line : null;
  });
}

/** Colors a diff once per side of each hunk, so a string of many lines keeps its color. */
function changeColors(
  lines: readonly DiffLine[],
  path: string,
  scheme: CodeScheme
): (CodeLine | null)[] {
  const colors: (CodeLine | null)[] = lines.map(() => null);
  const paint = (hunk: readonly number[]) => {
    for (const side of ["removed", "added"] as const) {
      const rows = hunk.filter(row => ["context", side].includes(lines[row]!.kind));
      const colored = lineColors(
        rows.map(row => lines[row]!.text),
        path,
        scheme
      );
      rows.forEach((row, index) => {
        colors[row] = colored[index] ?? null;
      });
    }
  };
  let hunk: number[] = [];
  lines.forEach((line, row) => {
    if (line.kind !== "gap") return void hunk.push(row);
    paint(hunk);
    hunk = [];
  });
  paint(hunk);
  return colors;
}

/** The exact text, with its syntax colors when there are some. */
function ColoredText({ text, line }: { text: string; line: CodeLine | null | undefined }) {
  if (!line) return text;
  // The parts of a line never reorder.
  return line.map((part, index) => (
    <NativeText key={index} style={part.color ? { color: part.color } : undefined}>
      {part.text}
    </NativeText>
  ));
}

/** Characters that fit in one row of a request block at the current width and text size. */
function useColumns(sideSpace = SIDE_SPACE): number {
  const { width, fontScale } = useWindowDimensions();
  return (width - sideSpace) / (TEXT_SIZE * CHARACTER_EM * fontScale);
}

/** A text button that shows the rest of a long request. Nothing is cut without this control. */
function ShowMore({
  expanded,
  label,
  onToggle,
}: {
  expanded: boolean;
  label: string;
  onToggle(): void;
}) {
  const locale = useLocale();
  return (
    <Pressable
      accessibilityRole="button"
      accessibilityState={{ expanded }}
      onPress={onToggle}
      className="min-h-11 justify-center self-start pr-4 active:opacity-70"
    >
      <Text variant="meta" weight="medium" tone="brand">
        {expanded ? m.mobile_needs_you_show_less({}, { locale }) : label}
      </Text>
    </Pressable>
  );
}

/** The exact command or tool input. It wraps, so no part hides past the edge (US-018.AC-1). */
export function RequestText({
  text,
  language,
  moreLabel,
}: {
  text: string;
  /** A name that `highlightCode` knows. */
  language: string;
  moreLabel: string;
}) {
  const [expanded, setExpanded] = useState(false);
  const lines = text.split("\n");
  const colors = lineColors(lines, language, useCodeScheme());
  const long = wrappedLineCount(text, useColumns()) > MAX_TEXT_LINES;
  return (
    <View>
      <View className={cn(BLOCK, "px-3.25 py-3")}>
        <Text
          variant="code"
          selectable
          numberOfLines={long && !expanded ? MAX_TEXT_LINES : undefined}
          // A screen reader gets the full text also when the block is short.
          accessibilityLabel={text}
        >
          {lines.map((line, index) => (
            <Fragment key={index}>
              {index > 0 && "\n"}
              <ColoredText text={line} line={colors[index]} />
            </Fragment>
          ))}
        </Text>
      </View>
      {long && (
        <ShowMore
          expanded={expanded}
          label={moreLabel}
          onToggle={() => setExpanded(value => !value)}
        />
      )}
    </View>
  );
}

/** The colors of the transcript diff (`transcript/diff-block.tsx`). */
const LINE_STYLE: Record<
  Exclude<DiffLineKind, "gap">,
  { row: string; mark: string; tone: TextTone }
> = {
  context: { row: "", mark: " ", tone: "secondary" },
  added: { row: "bg-well", mark: "+", tone: "default" },
  removed: { row: "bg-destructive-tint", mark: "−", tone: "default" },
};

/** What a screen reader says for a line. It cannot read the mark. */
function lineLabel({ kind, text }: DiffLine, locale: Locale): string {
  const line = text || m.mobile_needs_you_empty_line({}, { locale });
  if (kind === "added") return m.mobile_needs_you_line_added({ line }, { locale });
  return kind === "removed" ? m.mobile_needs_you_line_removed({ line }, { locale }) : line;
}

/** The file and the changed lines. Marks and screen reader text carry the meaning, not color. */
export function RequestChange({
  change,
}: {
  change: Extract<PermissionSubject, { kind: "change" }>;
}) {
  const [expanded, setExpanded] = useState(false);
  const locale = useLocale();
  // One long line can fill the screen, so the limit counts screen rows.
  const columns = useColumns(SIDE_SPACE + 18);
  const summary = changeSummary(change, locale);
  const colors = changeColors(change.lines, change.path, useCodeScheme());
  let rows = 0;
  let fits = 0;
  for (const line of change.lines) {
    rows += line.kind === "gap" ? 1 : wrappedLineCount(line.text, columns);
    if (rows > MAX_CHANGE_LINES) break;
    fits += 1;
  }
  // The first line always shows. If it is longer than the limit, it shows complete.
  const short = Math.max(1, fits);
  const long = change.lines.length > short;
  const count = change.lines.length - short;
  const shown = expanded ? change.lines : change.lines.slice(0, short);

  return (
    <View>
      <View className={cn(BLOCK, "overflow-hidden")}>
        <View className="gap-0.5 border-b border-line-soft px-3.25 py-2.5">
          <Text variant="code" weight="medium" selectable>
            {change.path}
          </Text>
          <View className="flex-row items-center gap-2" accessible accessibilityLabel={summary}>
            {change.wholeFile ? (
              <Text variant="caption" tone="muted">
                {summary}
              </Text>
            ) : (
              <DiffStat additions={change.added} deletions={change.removed} />
            )}
            {change.everyMatch && (
              <Text variant="caption" tone="muted">
                {m.mobile_needs_you_in_every_match({}, { locale })}
              </Text>
            )}
          </View>
        </View>
        {shown.length > 0 && (
          <View className="py-1.5">
            {shown.map((line, index) => {
              // The lines never reorder, so the index is a stable key.
              if (line.kind === "gap") {
                return <View key={index} className="my-1.5 h-px bg-line-strong" />;
              }
              const style = LINE_STYLE[line.kind];
              return (
                <View
                  key={index}
                  accessible
                  accessibilityLabel={lineLabel(line, locale)}
                  className={cn("flex-row gap-2 px-3.25 py-px", style.row)}
                >
                  <Text variant="code" tone={style.tone}>
                    {style.mark}
                  </Text>
                  <Text variant="code" tone={style.tone} className="flex-1">
                    <ColoredText text={line.text} line={colors[index]} />
                  </Text>
                </View>
              );
            })}
          </View>
        )}
      </View>
      {long && (
        <ShowMore
          expanded={expanded}
          label={
            pluralForm(count, locale) === "one"
              ? m.mobile_needs_you_full_change_one({ count }, { locale })
              : m.mobile_needs_you_full_change_other({ count }, { locale })
          }
          onToggle={() => setExpanded(value => !value)}
        />
      )}
    </View>
  );
}
