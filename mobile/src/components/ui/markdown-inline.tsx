import { Linking, Text as NativeText } from "react-native";

import { cn } from "@/lib/cn";

import type { MarkdownInline } from "./markdown-model";

function openLink(href: string) {
  // Only web links open. Other schemes in agent text stay inert.
  if (/^https?:\/\//i.test(href)) void Linking.openURL(href);
}

export interface InlineProps {
  nodes: MarkdownInline[];
  /** Geist Mono is wide, so code in running text draws one step smaller. Headings keep their size. */
  codeSize?: "text" | "inherit";
}

/**
 * Inline markdown inside a `Text`. It uses the bare native Text, so each node inherits
 * the size and color of its block.
 */
export function Inline({ nodes, codeSize = "text" }: InlineProps) {
  return nodes.map((node, index) => {
    switch (node.type) {
      case "text":
        return node.text;
      case "break":
        return "\n";
      case "strong":
        return (
          <NativeText key={index} className="font-semibold">
            <Inline nodes={node.children} codeSize={codeSize} />
          </NativeText>
        );
      case "em":
        return (
          <NativeText key={index} className="italic">
            <Inline nodes={node.children} codeSize={codeSize} />
          </NativeText>
        );
      case "del":
        return (
          <NativeText key={index} className="line-through">
            <Inline nodes={node.children} codeSize={codeSize} />
          </NativeText>
        );
      case "code":
        return (
          <NativeText
            key={index}
            className={cn(
              "bg-code-bg font-mono text-fg-2",
              codeSize === "text" && "text-inline-code"
            )}
          >
            {node.text}
          </NativeText>
        );
      case "link":
        return (
          <NativeText
            key={index}
            className="text-brand-strong underline"
            accessibilityRole="link"
            onPress={() => openLink(node.href)}
          >
            <Inline nodes={node.children} codeSize={codeSize} />
          </NativeText>
        );
    }
  });
}
