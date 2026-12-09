/**
 * Markdown body renderer for S8 Messages rows.
 * Renders every body through CompozyOS `<Markdown>` in normal text color (even for failed
 * messages; failure is shown by a compact mark in the row header), converts outside-code
 * `#n` citations and `@member` mentions into neutral interactive controls, highlights
 * active search matches inside prose and inline code, and applies `useMessageClamp`.
 */
import { Children, cloneElement, isValidElement, type ReactElement, type ReactNode } from "react";

import { Markdown, cn, type MarkdownProps } from "@compozy/ui";

import { MessageClampToggle } from "@/components/assistant-ui/message-clamp-toggle";
import { SessionMentionChip } from "@/components/assistant-ui/session-composer-mention-chip";
import {
  MESSAGE_CLAMPED_CLASS,
  useMessageClamp,
} from "@/components/assistant-ui/use-message-clamp";

type MarkdownComponents = NonNullable<MarkdownProps["components"]>;

const INLINE_CODE_CLASS = "rounded-xs bg-code-bg px-1 py-px font-mono text-form-input text-fg";

/**
 * Converts `#12` citations and `@member` mentions outside fenced/inline code spans
 * into internal hash links allowed by Streamdown's safe URL transform.
 */
function prepareMarkdownBody(text: string): string {
  const segments = text.split(/(```[\s\S]*?```|`[^`\n]+`)/g);
  return segments
    .map((segment, index) => {
      if (index % 2 === 1) return segment;
      return segment
        .replace(/(^|[\s(])#(\d+)\b/g, "$1[#$2](#cite-$2)")
        .replace(/(^|[\s(])@([a-zA-Z0-9_-]+)/g, "$1[@$2](#member-$2)");
    })
    .join("");
}

function escapeRegExp(value: string): string {
  return value.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
}

function highlightString(text: string, needle: string): ReactNode {
  const pattern = new RegExp(escapeRegExp(needle), "gi");
  const nodes: ReactNode[] = [];
  let cursor = 0;
  for (const match of text.matchAll(pattern)) {
    if (match[0] === "") continue;
    const start = match.index;
    if (start > cursor) nodes.push(text.slice(cursor, start));
    nodes.push(
      <mark
        className="rounded-xxs bg-bar-fill px-0.5 text-fg-strong ring-1 ring-line-strong"
        data-slot="search-highlight"
        key={`hl-${start}`}
      >
        {match[0]}
      </mark>
    );
    cursor = start + match[0].length;
  }
  if (nodes.length === 0) return text;
  if (cursor < text.length) nodes.push(text.slice(cursor));
  return nodes;
}

function highlightChildren(node: ReactNode, needle: string): ReactNode {
  if (!needle) return node;
  if (typeof node === "string") return highlightString(node, needle);
  if (Array.isArray(node)) {
    return Children.map(node, child => highlightChildren(child, needle));
  }
  if (isValidElement<{ children?: ReactNode }>(node) && node.props.children !== undefined) {
    return cloneElement(node as ReactElement<{ children?: ReactNode }>, {
      children: highlightChildren(node.props.children, needle),
    });
  }
  return node;
}

export interface FeedMessageBodyProps {
  text: string;
  tone: "default" | "destructive";
  highlightQuery?: string;
  onJumpToSeq?: (seq: number) => void;
  onSelectMember?: (name: string) => void;
}

export function FeedMessageBody({
  text,
  highlightQuery,
  onJumpToSeq,
  onSelectMember,
}: FeedMessageBodyProps) {
  const { contentRef, clampable, clamped, expanded, toggle } = useMessageClamp();
  const source = prepareMarkdownBody(text);
  const needle = highlightQuery?.trim() ?? "";

  // Streamdown types every override with its loose element props; these read the standard ones.
  const highlightOverrides: MarkdownComponents = needle
    ? ({
        p: ({ children }: { children?: ReactNode }) => <p>{highlightChildren(children, needle)}</p>,
        li: ({ children }: { children?: ReactNode }) => (
          <li>{highlightChildren(children, needle)}</li>
        ),
        strong: ({ children }: { children?: ReactNode }) => (
          <strong className="font-semibold text-fg-strong">
            {highlightChildren(children, needle)}
          </strong>
        ),
        code: ({ className, children }: { className?: string; children?: ReactNode }) => {
          const isBlock = Boolean(className && className.includes("language-"));
          if (isBlock) {
            return <code className={className}>{highlightChildren(children, needle)}</code>;
          }
          return (
            <code className={cn(INLINE_CODE_CLASS, className)}>
              {highlightChildren(children, needle)}
            </code>
          );
        },
      } as MarkdownComponents)
    : {};

  return (
    <>
      <div
        className={cn(
          "min-w-0 text-fg [overflow-wrap:anywhere]",
          clamped ? MESSAGE_CLAMPED_CLASS : null
        )}
        data-clamped={clamped || undefined}
        data-testid="session-message-body"
        ref={contentRef}
      >
        <Markdown
          className="text-small-body leading-relaxed text-fg"
          compact
          components={{
            ...highlightOverrides,
            a: ({ href, children }) => {
              if (href?.startsWith("#cite-")) {
                const seq = Number(href.slice("#cite-".length));
                return (
                  <button
                    className="mx-0.5 inline-flex items-baseline rounded-xxs bg-surface-2 px-1 font-mono text-micro text-fg-strong underline-offset-2 outline-none hover:bg-selected hover:underline focus-visible:shadow-focus-ring"
                    onClick={() => onJumpToSeq?.(seq)}
                    type="button"
                  >
                    #{seq}
                  </button>
                );
              }
              if (href?.startsWith("#member-")) {
                const target = href.slice("#member-".length);
                return (
                  <SessionMentionChip
                    kind="session"
                    label={`@${target}`}
                    onOpen={onSelectMember ? () => onSelectMember(target) : undefined}
                    target={target}
                  />
                );
              }
              return (
                <a className="text-fg-2 underline decoration-fg-2 underline-offset-2" href={href}>
                  {needle ? highlightChildren(children, needle) : children}
                </a>
              );
            },
          }}
        >
          {source}
        </Markdown>
      </div>
      <MessageClampToggle
        clampable={clampable}
        className="-ml-1 justify-self-start"
        expanded={expanded}
        onToggle={toggle}
        testId="session-message-clamp-toggle"
      />
    </>
  );
}
