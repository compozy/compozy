import * as m from "@compozy/i18n/messages/transcript_cards";
import { useLocale } from "@compozy/i18n/react";
import { memo, use, type ImgHTMLAttributes, type ReactNode } from "react";

import {
  StreamMarkdown,
  type OpenUIFenceHost,
  type StreamMarkdownInlineCodeDecorator,
  type StreamMarkdownProps,
  type StreamMarkdownSlots,
} from "@compozy/ui";

import { usePrefersReducedMotion } from "@/components/assistant-ui/hooks/use-prefers-reduced-motion";
import { useSessionRuntimeRenderContext } from "../hooks/use-session-runtime-render-context";
import { useFilePathLinks } from "../hooks/use-file-path-links";
import { FilePathLinksContext, FilePathLinksProvidedContext } from "../lib/file-path-links-context";
import { FilePathAnchor, FilePathInlineCode, FilePathLocalLink } from "./file-path-link";
import { useSmoothStreamedText } from "../hooks/use-smooth-streamed-text";
import { useSmoothStreamingPreference } from "../hooks/use-smooth-streaming-preference";
import { useThrottledStreamingValue } from "../hooks/use-throttled-streaming-value";
import { composeStreamingDisplay } from "../lib/session-smooth-reveal";

function MessageImageReference({
  src,
  alt,
}: ImgHTMLAttributes<HTMLImageElement> | Record<string, unknown>) {
  const locale = useLocale();

  const pending = src === "streamdown:incomplete-image";
  const path = typeof src === "string" && !pending ? src : "";
  const label = typeof alt === "string" && alt ? alt : m.transcript_cards_image({}, { locale });
  return (
    <span title={path} aria-busy={pending || undefined}>
      {m.transcript_cards_image_2({}, { locale })} {label}]
      {path ? (
        <>
          {" "}
          <code>{path}</code>
        </>
      ) : null}
    </span>
  );
}

const MESSAGE_MARKDOWN_COMPONENTS = { img: MessageImageReference };

const decorateFilePathInlineCode: StreamMarkdownInlineCodeDecorator = code => (
  <FilePathInlineCode text={code.text} element={code.element} />
);

type FilePathMarkdownProps = Pick<
  StreamMarkdownProps,
  "components" | "inlineCodeDecorator" | "localLinkComponent"
>;

const PLAIN_MARKDOWN_PROPS: FilePathMarkdownProps = { components: MESSAGE_MARKDOWN_COMPONENTS };
// This session's paths: a click opens the viewer, Cmd/Ctrl-click the desktop editor (US-005).
const FILE_PATH_MARKDOWN_PROPS: FilePathMarkdownProps = {
  components: { ...MESSAGE_MARKDOWN_COMPONENTS, a: FilePathAnchor },
  inlineCodeDecorator: decorateFilePathInlineCode,
  localLinkComponent: FilePathLocalLink,
};

/** Path links apply only when this session has an action for them; otherwise plain markdown. */
function FilePathLinksScope({
  children,
}: {
  children: (markdownProps: FilePathMarkdownProps) => ReactNode;
}) {
  const links = useFilePathLinks();
  return (
    <FilePathLinksContext value={links}>
      {children(links ? FILE_PATH_MARKDOWN_PROPS : PLAIN_MARKDOWN_PROPS)}
    </FilePathLinksContext>
  );
}

export interface MessageMarkdownProps {
  content: string;
  streaming?: boolean;
  /**
   * Assistant prose only (ADR-008): reveal the streamed text smoothly, snap on
   * completion, and hand an open code block to the throttled highlighter
   * cadence. Off for reasoning, tool output, and everything that is not the
   * answer.
   */
  reveal?: boolean;
  /** Prose density; the reasoning panel uses `"relaxed"` to keep small headings with prose breaks. */
  compact?: StreamMarkdownProps["compact"];
  /** Inline nodes the content places with `composeMarkdownSlots` (transcript chips). */
  slots?: StreamMarkdownSlots;
  /** Operator-typed prose: authored line breaks and safe external links (`StreamMarkdown`). */
  authored?: boolean;
  /**
   * This session's assistant-authored prose: file paths in inline code and links open in the
   * session's viewer (and the editor on desktop). User turns and other sessions' reply cards
   * leave it off.
   */
  openPaths?: boolean;
  /** Assistant prose: `openui` fences render as component blocks through this host. */
  openUI?: OpenUIFenceHost;
}

// The reveal is presentation only: reduced motion and the client-local
// "Smooth streaming" preference both render chunks as they arrive.
function RevealedMarkdown({
  content,
  streaming,
  compact,
  openUI,
  markdownProps,
}: Required<Pick<MessageMarkdownProps, "content" | "streaming" | "compact">> & {
  openUI?: OpenUIFenceHost;
  markdownProps: FilePathMarkdownProps;
}) {
  const reducedMotion = usePrefersReducedMotion();
  const preference = useSmoothStreamingPreference();
  const animate = streaming && preference.enabled && !reducedMotion;
  const revealed = useSmoothStreamedText(content, animate);
  const highlighted = useThrottledStreamingValue(revealed, streaming);
  const display = streaming ? composeStreamingDisplay(revealed, highlighted) : content;
  return (
    <StreamMarkdown
      streaming={streaming}
      {...markdownProps}
      compact={compact}
      openUI={openUI}
      data-reveal={animate ? "smooth" : "direct"}
      data-testid="message-markdown"
    >
      {display}
    </StreamMarkdown>
  );
}

export const MessageMarkdown = memo(
  function MessageMarkdown({
    content,
    streaming = false,
    reveal = false,
    compact = false,
    slots,
    authored = false,
    openPaths = false,
    openUI,
  }: MessageMarkdownProps) {
    const render = (markdownProps: FilePathMarkdownProps) =>
      reveal ? (
        <RevealedMarkdown
          content={content}
          streaming={streaming}
          compact={compact}
          openUI={openUI}
          markdownProps={markdownProps}
        />
      ) : (
        <StreamMarkdown
          streaming={streaming}
          compact={compact}
          slots={slots}
          authored={authored}
          openUI={openUI}
          {...markdownProps}
        >
          {content}
        </StreamMarkdown>
      );
    // Path links resolve against a session's root, so they exist only inside its transcript;
    // anywhere else (no session) the markdown stays plain and needs no Query or router context.
    // Inside `SessionChatRuntimeProvider`, `FilePathLinksContext` is hoisted once per session
    // instead of mounting five hooks per message.
    const inSession = useSessionRuntimeRenderContext() !== null;
    const hasHoistedLinks = use(FilePathLinksProvidedContext);
    const hoistedLinks = use(FilePathLinksContext);
    if (openPaths && inSession) {
      if (hasHoistedLinks) {
        return render(hoistedLinks ? FILE_PATH_MARKDOWN_PROPS : PLAIN_MARKDOWN_PROPS);
      }
      return <FilePathLinksScope>{render}</FilePathLinksScope>;
    }
    return render(PLAIN_MARKDOWN_PROPS);
  },
  (prev, next) =>
    prev.content === next.content &&
    prev.streaming === next.streaming &&
    prev.reveal === next.reveal &&
    prev.compact === next.compact &&
    prev.slots === next.slots &&
    prev.authored === next.authored &&
    prev.openPaths === next.openPaths &&
    prev.openUI === next.openUI
);
