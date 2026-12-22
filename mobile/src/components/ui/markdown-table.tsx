import { ScrollView, useWindowDimensions, View } from "react-native";

import { Inline } from "./markdown-inline";
import { inlineText, type MarkdownColumn, type MarkdownInline } from "./markdown-model";
import { Text } from "./text";

const CELL_PADDING = 12;
/** Width of one monospace character in the `meta` size. Other text is narrower. */
const CHAR_WIDTH = 10;
const MIN_COLUMN = 64;
const MAX_COLUMN = 260;

const ALIGN_CLASS: Record<MarkdownColumn["align"], string> = {
  left: "text-left",
  center: "text-center",
  right: "text-right",
};

/** The longest line of a cell, in characters. */
function lineLength(cell: MarkdownInline[]): number {
  return Math.max(
    ...inlineText(cell)
      .split("\n")
      .map(line => line.length)
  );
}

/**
 * Column widths from the text length. Each row lays out on its own, so all rows need
 * the same widths. Longer text wraps inside its cell.
 */
function columnWidths(
  columns: MarkdownColumn[],
  rows: MarkdownInline[][][],
  fontScale: number
): number[] {
  return columns.map((column, index) => {
    const longest = Math.max(
      lineLength(column.header),
      ...rows.map(row => lineLength(row[index] ?? []))
    );
    const width = longest * CHAR_WIDTH * fontScale + CELL_PADDING * 2;
    return Math.round(Math.min(MAX_COLUMN * fontScale, Math.max(MIN_COLUMN, width)));
  });
}

export interface MarkdownTableProps {
  columns: MarkdownColumn[];
  rows: MarkdownInline[][][];
}

/** A markdown table. It fills the width, and scrolls sideways when its columns need more. */
export function MarkdownTable({ columns, rows }: MarkdownTableProps) {
  const { fontScale } = useWindowDimensions();
  const widths = columnWidths(columns, rows, fontScale);

  const renderRow = (cells: MarkdownInline[][], header: boolean) =>
    columns.map((column, index) => {
      const width = widths[index];
      return (
        <View
          key={index}
          // Extra space goes to the columns in proportion, the same way in every row. Yoga
          // ignores `flexBasis` in a horizontal scroll view, so the base is `width`.
          style={{ width, flexGrow: width, paddingHorizontal: CELL_PADDING }}
          className="shrink-0 py-2"
        >
          <Text
            variant="meta"
            weight={header ? "medium" : "normal"}
            selectable
            className={ALIGN_CLASS[column.align]}
          >
            <Inline nodes={cells[index] ?? []} />
          </Text>
        </View>
      );
    });

  return (
    <View className="overflow-hidden rounded-lg border border-line">
      <ScrollView
        horizontal
        showsHorizontalScrollIndicator={false}
        contentContainerClassName="grow"
      >
        <View className="grow">
          <View className="flex-row bg-surface-2">
            {renderRow(
              columns.map(column => column.header),
              true
            )}
          </View>
          {rows.map((row, index) => (
            <View key={index} className="flex-row border-t border-line">
              {renderRow(row, false)}
            </View>
          ))}
        </View>
      </ScrollView>
    </View>
  );
}
