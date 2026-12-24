import Square from "lucide-react-native/icons/square";
import SquareCheck from "lucide-react-native/icons/square-check";
import { memo, useState } from "react";
import { View } from "react-native";

import { cn } from "@/lib/cn";

import { CodeBlock } from "./code-block";
import { Icon } from "./icon";
import { Inline } from "./markdown-inline";
import { growMarkdown, type MarkdownBlock, type MarkdownListItem } from "./markdown-model";
import { MarkdownTable } from "./markdown-table";
import { Text, type TextVariant } from "./text";

const HEADING_VARIANT: Record<number, TextVariant> = { 1: "title", 2: "heading", 3: "heading" };

/** The bullet, number, or task box before a list item. */
function Marker({ item, label }: { item: MarkdownListItem; label: string }) {
  if (item.checked === undefined) {
    return (
      <Text variant="body" tone="muted" className="min-w-5 text-right">
        {label}
      </Text>
    );
  }
  return (
    <View
      accessible
      accessibilityRole="checkbox"
      accessibilityState={{ checked: item.checked, disabled: true }}
      className="min-w-5 items-end pt-1"
    >
      <Icon icon={item.checked ? SquareCheck : Square} size={17} color="muted-foreground" />
    </View>
  );
}

/** A finished block of a reply that streams keeps its object, so it does not render again. */
const Block = memo(function Block({ block }: { block: MarkdownBlock }) {
  switch (block.type) {
    case "heading":
      return (
        <Text
          variant={HEADING_VARIANT[block.level] ?? "body"}
          weight="semibold"
          tone="strong"
          accessibilityRole="header"
        >
          <Inline nodes={block.children} codeSize="inherit" />
        </Text>
      );
    case "paragraph":
      return (
        <Text variant="body" selectable>
          <Inline nodes={block.children} />
        </Text>
      );
    case "code":
      return <CodeBlock code={block.code} language={block.language} />;
    case "rule":
      return <View className="h-px bg-line" />;
    case "table":
      return <MarkdownTable columns={block.columns} rows={block.rows} />;
    case "quote":
      return (
        <View className="gap-2 border-l-2 border-line-strong pl-3">
          {block.children.map((child, index) => (
            <Block key={index} block={child} />
          ))}
        </View>
      );
    case "list":
      return (
        <View className="gap-1.5">
          {block.items.map((item, index) => (
            <View key={index} className="flex-row gap-2">
              <Marker item={item} label={block.ordered ? `${block.start + index}.` : "•"} />
              <View className="flex-1 gap-1.5">
                {item.blocks.map((child, childIndex) => (
                  <Block key={childIndex} block={child} />
                ))}
              </View>
            </View>
          ))}
        </View>
      );
  }
});

export interface MarkdownProps {
  /** Agent markdown text. */
  children: string;
  className?: string;
}

/** Renders agent markdown with app primitives. Links open in the browser; images show alt text. */
export function Markdown({ children, className }: MarkdownProps) {
  const [last, setLast] = useState(() => growMarkdown(null, children));
  const parsed = last.source === children ? last : growMarkdown(last, children);
  if (parsed !== last) setLast(parsed);
  return (
    <View className={cn("gap-3", className)}>
      {parsed.blocks.map((block, index) => (
        <Block key={index} block={block} />
      ))}
    </View>
  );
}
