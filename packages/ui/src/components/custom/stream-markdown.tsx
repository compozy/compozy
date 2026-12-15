"use client";

import * as React from "react";
import type { Components } from "streamdown";

import { normalizeCompozyCodeLanguage } from "../../lib/code-theme";
import { cn } from "../../lib/utils";
import { CodeBlock } from "./code-block";
import type { OpenUIFenceHost } from "./component-block/openui/types";
import { MarkdownMermaid } from "./markdown-mermaid";
import { Markdown, type MarkdownProps } from "./markdown";
import { extendSafeMarkdownPlugins } from "./markdown-plugins";
import { INLINE_CODE_CLASS } from "./markdown-components";
import { MarkdownAuthoredAnchor } from "./markdown-authored-anchor";
import { remarkAuthoredLineBreaks } from "./markdown-line-breaks";
import { remarkRelativeUrls } from "./markdown-relative-urls";
import {
  MARKDOWN_LOCAL_LINK_TAG,
  rehypeMarkdownLocalLinks,
  remarkMarkdownLocalLinks,
} from "./markdown-local-links";
import {
  MARKDOWN_SLOT_TAG,
  rehypeMarkdownSlots,
  remarkMarkdownSlotLiterals,
  restoreSlotText,
  type StreamMarkdownSlots,
} from "./markdown-slots";
import { StreamMarkdownOpenUIBlock, StreamMarkdownOpenUIFence } from "./stream-markdown-openui";
import {
  StreamMarkdownOpenUIContext,
  createOpenUIBlockSplit,
  streamMarkdownOpenUI,
} from "./stream-markdown-openui-context";

type StreamMarkdownCodeProps = React.ComponentProps<"code"> & {
  node?: unknown;
  inline?: boolean;
  metastring?: string;
  "data-block"?: unknown;
};

/** Decorates rendered inline code; receives its literal text and the default element. */
export type StreamMarkdownInlineCodeDecorator = (code: {
  text: string;
  element: React.ReactElement;
}) => React.ReactNode;

/** Renders a link the safe mode would block; receives the authored destination. */
export type StreamMarkdownLocalLinkComponent = React.ComponentType<{
  href: string;
  children: React.ReactNode;
}>;

const StreamMarkdownStreamingContext = React.createContext(false);
const StreamMarkdownInlineCodeContext = React.createContext<
  StreamMarkdownInlineCodeDecorator | undefined
>(undefined);
type RenderLocalLink = (href: string, children: React.ReactNode) => React.ReactNode;
const StreamMarkdownLocalLinkContext = React.createContext<RenderLocalLink | undefined>(undefined);
const LOCAL_LINK_RENDERERS = new WeakMap<StreamMarkdownLocalLinkComponent, RenderLocalLink>();

function localLinkRenderer(
  LocalLink: StreamMarkdownLocalLinkComponent | undefined
): RenderLocalLink | undefined {
  if (!LocalLink) return undefined;
  let renderer = LOCAL_LINK_RENDERERS.get(LocalLink);
  if (!renderer) {
    renderer = (href, linkChildren) => <LocalLink href={href}>{linkChildren}</LocalLink>;
    LOCAL_LINK_RENDERERS.set(LocalLink, renderer);
  }
  return renderer;
}

function extractCodeLanguage(className?: string): string {
  const match = /language-([-\w]+)/.exec(className ?? "");
  return match?.[1]?.toLowerCase() ?? "";
}

function toCodeString(children: React.ReactNode): string {
  return React.Children.toArray(children).join("").replace(/\n$/, "");
}

/** The zero-based start line of a hast node, relative to its Streamdown block. */
function nodeStartLine(node: unknown): number | undefined {
  const line = (node as { position?: { start?: { line?: unknown } } } | undefined)?.position?.start
    ?.line;
  return typeof line === "number" ? line - 1 : undefined;
}

function StreamMarkdownCode({
  children,
  className,
  node,
  inline: _inline,
  metastring: _metastring,
  "data-block": dataBlock,
  ...props
}: StreamMarkdownCodeProps) {
  const streaming = React.use(StreamMarkdownStreamingContext);
  const decorateInlineCode = React.use(StreamMarkdownInlineCodeContext);
  const openUI = React.use(StreamMarkdownOpenUIContext);
  const code = toCodeString(children);
  const rawLanguage = extractCodeLanguage(className);
  const isBlock = dataBlock !== undefined || rawLanguage !== "" || code.includes("\n");

  if (isBlock) {
    if (rawLanguage === "mermaid") return <MarkdownMermaid code={code} streaming={streaming} />;
    if (rawLanguage === "openui" && openUI) {
      return (
        <StreamMarkdownOpenUIFence
          code={code}
          line={nodeStartLine(node)}
          openUI={openUI}
          streaming={streaming}
        />
      );
    }
    const normalizedLanguage = normalizeCompozyCodeLanguage(rawLanguage);
    return (
      <CodeBlock
        code={code}
        language={rawLanguage || undefined}
        caption={rawLanguage ? (normalizedLanguage ?? rawLanguage) : undefined}
        copyable
        density="compact"
        streaming={streaming}
        className="my-5"
      />
    );
  }

  // Inline code uses the shared Markdown recipe (one grammar, both entry points).
  const element = (
    <code className={cn(INLINE_CODE_CLASS, className)} {...props}>
      {children}
    </code>
  );
  return decorateInlineCode ? decorateInlineCode({ text: code, element }) : element;
}

const STREAM_MARKDOWN_COMPONENTS: Partial<Components> = {
  code: StreamMarkdownCode,
  inlineCode: StreamMarkdownCode,
};

const NO_SLOTS: StreamMarkdownSlots = {};
const StreamMarkdownSlotsContext = React.createContext<StreamMarkdownSlots>(NO_SLOTS);

function StreamMarkdownSlotNode({
  "data-markdown-slot": id,
  "data-markdown-slot-literal": literal,
}: {
  "data-markdown-slot"?: string;
  "data-markdown-slot-literal"?: string;
}) {
  const slots = React.use(StreamMarkdownSlotsContext);
  const slot = id !== undefined && Object.hasOwn(slots, id) ? slots[id] : undefined;
  if (!slot) return null;
  // A link label or raw HTML holds only text, so the slot reads as its literal there.
  return <>{literal === "true" ? slot.text : slot.node}</>;
}

// Code text keeps each slot's sentinel; it reads as the slot's literal text.
function StreamMarkdownSlotCode({ children, ...props }: StreamMarkdownCodeProps) {
  const slots = React.use(StreamMarkdownSlotsContext);
  const restored = React.Children.map(children, child =>
    typeof child === "string" ? restoreSlotText(child, slots) : child
  );
  return <StreamMarkdownCode {...props}>{restored}</StreamMarkdownCode>;
}

const SLOT_COMPONENTS = {
  ...STREAM_MARKDOWN_COMPONENTS,
  code: StreamMarkdownSlotCode,
  inlineCode: StreamMarkdownSlotCode,
  [MARKDOWN_SLOT_TAG]: StreamMarkdownSlotNode,
} as Partial<Components>;

function StreamMarkdownLocalLink({
  "data-href": href,
  children,
}: {
  "data-href"?: string;
  children?: React.ReactNode;
}) {
  const renderLocalLink = React.use(StreamMarkdownLocalLinkContext);
  if (!renderLocalLink || href === undefined) return <>{children}</>;
  return renderLocalLink(href, children);
}

const LOCAL_LINK_COMPONENTS = {
  [MARKDOWN_LOCAL_LINK_TAG]: StreamMarkdownLocalLink,
} as Partial<Components>;

// Streamdown caches parsers by plugin identity, so each combination is built once.
// Bound the map so opening many distinct `linkBase` directories cannot retain parsers forever.
const MAX_PLUGIN_CACHE_ENTRIES = 64;
const PLUGIN_CACHE = new Map<string, ReturnType<typeof extendSafeMarkdownPlugins>>();

function streamMarkdownPlugins(
  slotted: boolean,
  authored: boolean,
  localLinks: boolean,
  linkBase: string | undefined
) {
  if (!slotted && !authored && !localLinks && linkBase === undefined) return undefined;
  const key = `${slotted}:${authored}:${localLinks}:${linkBase ?? "\u0000"}`;
  let plugins = PLUGIN_CACHE.get(key);
  if (plugins) {
    // Refresh LRU recency.
    PLUGIN_CACHE.delete(key);
    PLUGIN_CACHE.set(key, plugins);
    return plugins;
  }
  plugins = extendSafeMarkdownPlugins({
    remark: [
      // Runs first, so the routed-link pass sees root-anchored paths.
      ...(linkBase !== undefined
        ? [
            [remarkRelativeUrls, { base: linkBase }] as [
              typeof remarkRelativeUrls,
              { base: string },
            ],
          ]
        : []),
      ...(slotted ? [remarkMarkdownSlotLiterals] : []),
      ...(authored ? [remarkAuthoredLineBreaks] : []),
      ...(localLinks ? [remarkMarkdownLocalLinks] : []),
    ],
    rehype: [
      ...(slotted ? [rehypeMarkdownSlots] : []),
      ...(localLinks ? [rehypeMarkdownLocalLinks] : []),
    ],
  });
  if (PLUGIN_CACHE.size >= MAX_PLUGIN_CACHE_ENTRIES) {
    const oldest = PLUGIN_CACHE.keys().next().value;
    if (oldest !== undefined) PLUGIN_CACHE.delete(oldest);
  }
  PLUGIN_CACHE.set(key, plugins);
  return plugins;
}

const AUTHORED_COMPONENTS: Partial<Components> = { a: MarkdownAuthoredAnchor };

// Cache the 8 static base component maps and per-custom-override merges so `Streamdown`
// receives a referentially identical `components` prop across every streaming frame.
const BASE_COMPONENTS_BY_FLAGS = new Map<number, Partial<Components>>();
const MERGED_COMPONENTS_BY_BASE = new WeakMap<
  Partial<Components>,
  WeakMap<Partial<Components>, Partial<Components>>
>();

function resolveStreamMarkdownComponents(
  hasSlots: boolean,
  authored: boolean,
  hasLocalLink: boolean,
  components: Partial<Components> | undefined
): Partial<Components> {
  const flags = (hasSlots ? 1 : 0) | (authored ? 2 : 0) | (hasLocalLink ? 4 : 0);
  let base = BASE_COMPONENTS_BY_FLAGS.get(flags);
  if (!base) {
    base = {
      ...(hasSlots ? SLOT_COMPONENTS : STREAM_MARKDOWN_COMPONENTS),
      ...(authored ? AUTHORED_COMPONENTS : undefined),
      ...(hasLocalLink ? LOCAL_LINK_COMPONENTS : undefined),
    };
    BASE_COMPONENTS_BY_FLAGS.set(flags, base);
  }
  if (!components) return base;
  let byOverride = MERGED_COMPONENTS_BY_BASE.get(base);
  if (!byOverride) {
    byOverride = new WeakMap();
    MERGED_COMPONENTS_BY_BASE.set(base, byOverride);
  }
  let merged = byOverride.get(components);
  if (!merged) {
    merged = { ...base, ...components };
    byOverride.set(components, merged);
  }
  return merged;
}

export interface StreamMarkdownProps extends Omit<React.ComponentProps<"div">, "children"> {
  children: string;
  streaming?: boolean;
  /** Density forwarded to `<Markdown>`; see `MarkdownProps["compact"]`. */
  compact?: MarkdownProps["compact"];
  /** Inline nodes rendered where a `composeMarkdownSlots` source places them. */
  slots?: StreamMarkdownSlots;
  /**
   * Typed chat input rather than model output: each authored line break
   * renders as a line break, and links open externally behind the safe
   * external-link affordance (`MarkdownAuthoredAnchor`).
   */
  authored?: boolean;
  components?: MarkdownProps["components"];
  /**
   * Decorates each inline code span after slot literals are restored: it
   * receives the code's literal text and the default rendered element, and
   * returns what renders in its place.
   */
  inlineCodeDecorator?: StreamMarkdownInlineCodeDecorator;
  /**
   * Renders each link the safe mode would block as `[blocked]`, other than
   * http(s), mailto, and script-capable destinations, with its authored href.
   * Without it those links keep the blocked rendering.
   */
  localLinkComponent?: StreamMarkdownLocalLinkComponent;
  /**
   * The rendered document's root-relative directory (`docs/specs`). Document-relative link and
   * image URLs become root-anchored paths (`/docs/specs/a.md`) before the safe-mode passes, which
   * would otherwise resolve them against the site root.
   */
  linkBase?: string;
  /**
   * Renders each `openui` fence as a component block (agent-authored blocks). Without it, an
   * `openui` fence is a plain code block.
   */
  openUI?: OpenUIFenceHost;
}

/**
 * Streaming wrapper around `<Markdown />` for chat threads. Reuses the canonical
 * prose grammar but swaps in the Compozy `<CodeBlock>` for fenced code blocks (with
 * copy + syntax highlighting). Inline code uses the shared Markdown recipe.
 * It carries no reading measure: prose, tables, and code fill the container, so
 * a surface that wants a measure sets it through `className`.
 */
function StreamMarkdown({
  children,
  streaming = false,
  compact = false,
  slots,
  authored = false,
  components,
  inlineCodeDecorator,
  localLinkComponent: LocalLink,
  linkBase,
  openUI,
  className,
  ...props
}: StreamMarkdownProps) {
  const hasSlots = slots !== undefined;
  const hasLocalLink = LocalLink !== undefined;
  const mergedComponents = resolveStreamMarkdownComponents(
    hasSlots,
    authored,
    hasLocalLink,
    components
  );
  // One block split per instance: Streamdown memoizes on the parse function's identity.
  const [openUIBlocks] = React.useState(createOpenUIBlockSplit);
  const markdown = (
    <Markdown
      data-slot="stream-markdown"
      streaming={streaming}
      compact={compact}
      components={mergedComponents}
      plugins={streamMarkdownPlugins(hasSlots, authored, hasLocalLink, linkBase)}
      parseBlocks={openUI ? openUIBlocks.parse : undefined}
      blockComponent={openUI ? StreamMarkdownOpenUIBlock : undefined}
      className={cn(authored && "[&_:not(pre)>code]:whitespace-pre-wrap", className)}
      {...props}
    >
      {children}
    </Markdown>
  );
  return (
    <StreamMarkdownStreamingContext value={streaming}>
      <StreamMarkdownSlotsContext value={slots ?? NO_SLOTS}>
        <StreamMarkdownInlineCodeContext value={inlineCodeDecorator}>
          <StreamMarkdownLocalLinkContext value={localLinkRenderer(LocalLink)}>
            <StreamMarkdownOpenUIContext
              value={streamMarkdownOpenUI(openUI, children, openUIBlocks)}
            >
              {markdown}
            </StreamMarkdownOpenUIContext>
          </StreamMarkdownLocalLinkContext>
        </StreamMarkdownInlineCodeContext>
      </StreamMarkdownSlotsContext>
    </StreamMarkdownStreamingContext>
  );
}

export { StreamMarkdown };
