"use client";
import { localizedLabel } from "../../lib/localized-label";

import * as m from "@compozy/i18n/messages/ui_controls";
import { useLocale } from "@compozy/i18n/react";
import * as React from "react";
import { toast } from "../sonner-toast";

import { AlertTriangleIcon, CheckIcon, CopyIcon } from "../../icons";
import type { CodeBlockThemeMode } from "../../lib/code-theme";
import type { HighlightedCodeToken } from "../../lib/shiki-highlighter";
import { cn } from "../../lib/utils";
import { writeClipboard } from "../../lib/write-clipboard";
import { Button } from "../button";
import { Spinner } from "../spinner";
import { Eyebrow } from "./eyebrow";
import { useCodeBlock } from "./hooks/use-code-block";
import { useOverflowFocus } from "./hooks/use-overflow-focus";

export type { CodeBlockHighlightState } from "./hooks/use-code-block";

export interface CodeBlockProps extends Omit<React.ComponentProps<"div">, "children"> {
  caption?: string;
  code: string;
  copyable?: boolean;
  copiedLabel?: string;
  copyFailedLabel?: string;
  copyLabel?: string;
  density?: CodeBlockDensity;
  highlightLines?: readonly number[];
  /**
   * Lines the caller already highlighted (for example at build time by an MDX pipeline). They are
   * rendered inside the frame as given, so their colours are in the served HTML, and the client
   * highlighter does not run. `code` still feeds the copy button.
   */
  highlighted?: React.ReactNode;
  language?: string;
  showLineNumbers?: boolean;
  showPrompt?: boolean;
  streaming?: boolean;
  themeMode?: CodeBlockThemeMode;
  truncateLines?: number;
  wrapLines?: boolean;
}

export type CodeBlockDensity = "default" | "compact";

export interface CopyIconButtonProps extends Omit<
  React.ComponentProps<typeof Button>,
  "children" | "value"
> {
  copiedLabel?: string;
  copiedToastLabel?: string;
  copyFailedLabel?: string;
  copyFailedToastLabel?: string;
  copyLabel?: string;
  /** The text to copy. Pass a function for text that costs time to build: it runs on each copy. */
  value: string | (() => string | Promise<string>);
}

type CopyState = "idle" | "pending" | "copied" | "failed";

const COPY_FEEDBACK_MS = 1500;
const EMPTY_LINE = "\u00A0";

function codeBlockPreClassName({
  clamped,
  compact,
  copyable,
  labeled,
  wrapLines,
}: {
  clamped: boolean;
  compact: boolean;
  copyable: boolean;
  labeled: boolean;
  wrapLines: boolean;
}): string {
  const clampClass = compact
    ? "max-h-[calc(var(--code-block-lines)*1.5em+1.5rem)] overflow-y-auto"
    : "max-h-[calc(var(--code-block-lines)*1.5em+2rem)] overflow-y-auto";
  return cn(
    "min-w-0 overflow-x-auto font-mono text-fg focus-visible:shadow-focus-inset focus-visible:outline-none",
    "[scrollbar-width:thin] [scrollbar-color:var(--color-line-strong)_transparent]",
    "[&::-webkit-scrollbar]:h-1.5 [&::-webkit-scrollbar]:w-1.5",
    "[&::-webkit-scrollbar-track]:bg-transparent",
    "[&::-webkit-scrollbar-thumb]:rounded-pill [&::-webkit-scrollbar-thumb]:bg-line-strong",
    "text-code-block",
    compact ? "px-3 py-2" : "px-5 py-4",
    wrapLines ? "whitespace-pre-wrap wrap-anywhere" : "whitespace-pre",
    labeled ? "pt-1.5" : null,
    // The source always reads left to right. The copy button follows the frame.
    copyable && !labeled
      ? compact
        ? "[:dir(ltr)>&]:pr-10 [:dir(rtl)>&]:pl-10"
        : "[:dir(ltr)>&]:pr-12 [:dir(rtl)>&]:pl-12"
      : null,
    clamped ? clampClass : null
  );
}

// A completed line keeps its tokens between streaming ticks, so only new lines render.
const CodeBlockLine = React.memo(function CodeBlockLine({
  highlighted,
  line,
  lineNumber,
  showLineNumbers,
  tokens,
  withPrompt,
}: {
  highlighted: boolean;
  line: string;
  lineNumber: number;
  showLineNumbers: boolean;
  tokens?: HighlightedCodeToken[];
  withPrompt: boolean;
}) {
  return (
    <span
      data-slot="code-block-line"
      data-line-number={lineNumber}
      data-highlighted={highlighted ? "true" : undefined}
      className={cn(
        "block min-h-[1.5em]",
        showLineNumbers ? "grid grid-cols-[2.25rem_minmax(0,1fr)] gap-3" : null,
        highlighted ? "-mx-2 rounded-xs bg-selected px-2" : null
      )}
    >
      {showLineNumbers ? (
        <span
          data-slot="code-block-line-number"
          aria-hidden="true"
          className="select-none text-right text-faint tabular-nums"
        >
          {lineNumber}
        </span>
      ) : null}
      <span data-slot="code-block-line-content" className="min-w-0">
        {withPrompt ? (
          <span
            data-slot="code-block-prompt"
            aria-hidden="true"
            className="text-success select-none"
          >
            {"$ "}
          </span>
        ) : null}
        {renderCodeLine(line, tokens)}
      </span>
    </span>
  );
});

/**
 * Code block per DESIGN.md §4. Canvas-deep container, `--font-mono` body on
 * the shared block-code tier (`--text-code-block`, same as JsonViewer),
 * Vitesse syntax highlighting, optional language eyebrow, and a ghost copy
 * button. `showPrompt` opts into the accent `$ ` shell prompt — reach for it
 * only when the block really is a terminal transcript.
 */
function CodeBlock({
  caption,
  code,
  language,
  showPrompt = false,
  copyable = true,
  copyLabel: providedCopyLabel,
  copiedLabel: providedCopiedLabel,
  copyFailedLabel: providedCopyFailedLabel,
  density = "default",
  themeMode = "auto",
  truncateLines,
  showLineNumbers = false,
  highlightLines,
  highlighted,
  streaming = false,
  wrapLines = false,
  className,
  ...props
}: CodeBlockProps) {
  const locale = useLocale();
  const copyLabel = localizedLabel(providedCopyLabel, m.ui_controls_copy_to_clipboard, locale);
  const copiedLabel = localizedLabel(providedCopiedLabel, m.ui_controls_copied, locale);
  const copyFailedLabel = localizedLabel(
    providedCopyFailedLabel,
    m.ui_controls_copy_failed,
    locale
  );
  const {
    clampedLines,
    displayLines,
    highlightedCode,
    highlightedLineNumbers,
    highlightState,
    normalizedLanguage,
    resolvedThemeName,
  } = useCodeBlock({
    code,
    highlightLines,
    language,
    prerendered: highlighted !== undefined,
    streaming,
    themeMode,
    truncateLines,
  });
  const scrollFocus = useOverflowFocus();
  const label = caption ?? language;

  return (
    <div
      data-slot="code-block"
      data-highlight-state={highlightState}
      data-language={normalizedLanguage ?? undefined}
      data-density={density}
      data-theme={resolvedThemeName}
      className={cn(
        "relative min-w-0 max-w-full overflow-hidden border border-line",
        density === "compact" ? "rounded-sm bg-code-bg" : "rounded-lg bg-code-bg",
        className
      )}
      {...props}
    >
      {label ? (
        <Eyebrow
          data-slot="code-block-language"
          className={cn(
            "block wrap-anywhere text-subtle",
            density === "compact" ? "px-3 pt-2" : "px-5 pt-3",
            copyable && "min-h-8 pe-12 pointer-coarse:min-h-10"
          )}
        >
          {label}
        </Eyebrow>
      ) : null}
      {copyable ? (
        <CopyIconButton
          value={code}
          copyLabel={copyLabel}
          copiedLabel={copiedLabel}
          copyFailedLabel={copyFailedLabel}
          className={cn(
            "absolute pointer-coarse:size-8 text-subtle hover:text-fg data-[copied=true]:text-success data-[copy-state=failed]:text-destructive data-[copy-state=failed]:hover:text-destructive",
            density === "compact" ? "top-1.5 end-1.5" : "top-2 end-2"
          )}
        />
      ) : null}
      <pre
        data-slot="code-block-pre"
        dir="ltr"
        {...scrollFocus}
        style={
          clampedLines ? ({ "--code-block-lines": clampedLines } as React.CSSProperties) : undefined
        }
        className={codeBlockPreClassName({
          clamped: Boolean(clampedLines),
          compact: density === "compact",
          copyable,
          labeled: Boolean(label),
          wrapLines,
        })}
      >
        <span className={wrapLines ? "block" : "block w-max min-w-full"}>
          {highlighted ?? (
            <code data-slot="code-block-code">
              {displayLines.map(({ id, line, lineNumber }, index) => (
                <CodeBlockLine
                  key={id}
                  highlighted={highlightedLineNumbers.has(lineNumber)}
                  line={line}
                  lineNumber={lineNumber}
                  showLineNumbers={showLineNumbers}
                  tokens={highlightedCode?.[index]?.tokens}
                  withPrompt={showPrompt && shouldRenderPrompt(line)}
                />
              ))}
            </code>
          )}
        </span>
      </pre>
    </div>
  );
}

function CopyIconButton({
  className,
  copiedLabel: providedCopiedLabel,
  copiedToastLabel: providedCopiedToastLabel,
  copyFailedLabel: providedCopyFailedLabel,
  copyFailedToastLabel: providedCopyFailedToastLabel,
  copyLabel: providedCopyLabel,
  onClick,
  value,
  variant = "ghost",
  size = "icon-xs",
  type = "button",
  ...props
}: CopyIconButtonProps) {
  const locale = useLocale();
  const copiedLabel = localizedLabel(providedCopiedLabel, m.ui_controls_copied, locale);
  const copiedToastLabel = localizedLabel(
    providedCopiedToastLabel,
    m.ui_controls_copied_to_clipboard,
    locale
  );
  const copyFailedLabel = localizedLabel(
    providedCopyFailedLabel,
    m.ui_controls_copy_failed,
    locale
  );
  const copyFailedToastLabel = localizedLabel(
    providedCopyFailedToastLabel,
    m.ui_controls_couldnt_copy_to_clipboard,
    locale
  );
  const copyLabel = localizedLabel(providedCopyLabel, m.ui_controls_copy_to_clipboard, locale);
  const [copyState, setCopyState] = React.useState<CopyState>("idle");
  const copyFeedbackTimerRef = React.useRef<ReturnType<typeof setTimeout> | null>(null);
  const copyRequestRef = React.useRef(0);
  const pending = React.useRef(false);

  React.useEffect(
    () => () => {
      if (copyFeedbackTimerRef.current) {
        clearTimeout(copyFeedbackTimerRef.current);
      }
    },
    []
  );

  const scheduleReset = () => {
    if (copyFeedbackTimerRef.current) {
      clearTimeout(copyFeedbackTimerRef.current);
    }
    copyFeedbackTimerRef.current = setTimeout(() => setCopyState("idle"), COPY_FEEDBACK_MS);
  };

  const handleCopy = async () => {
    if (pending.current) return;
    const requestID = copyRequestRef.current + 1;
    copyRequestRef.current = requestID;
    if (copyFeedbackTimerRef.current) {
      clearTimeout(copyFeedbackTimerRef.current);
      copyFeedbackTimerRef.current = null;
    }
    let copied = false;
    try {
      const text = typeof value === "function" ? value() : value;
      if (typeof text !== "string") {
        pending.current = true;
        setCopyState("pending");
      }
      copied = await writeClipboard(text);
    } catch {
      // A value factory can fail before the browser receives a write.
      copied = false;
    }
    if (requestID !== copyRequestRef.current) return;
    pending.current = false;
    const nextState: CopyState = copied ? "copied" : "failed";
    setCopyState(nextState);
    if (copied) {
      toast.success(copiedToastLabel);
    } else {
      toast.error(copyFailedToastLabel);
    }
    scheduleReset();
  };

  const ariaLabel =
    copyState === "copied" ? copiedLabel : copyState === "failed" ? copyFailedLabel : copyLabel;

  return (
    <Button
      {...props}
      type={type}
      variant={variant}
      size={size}
      aria-label={ariaLabel}
      aria-busy={copyState === "pending" || props["aria-busy"]}
      disabled={copyState === "pending" || props.disabled}
      aria-live="polite"
      data-slot="code-block-copy"
      data-copy-state={copyState}
      data-copied={copyState === "copied" ? "true" : undefined}
      onClick={event => {
        onClick?.(event);
        if (!event.defaultPrevented) void handleCopy();
      }}
      className={className}
    >
      {copyState === "pending" ? (
        <Spinner className="size-3" aria-hidden="true" />
      ) : copyState === "copied" ? (
        <CheckIcon className="size-3" data-slot="copy-success-icon" />
      ) : copyState === "failed" ? (
        <AlertTriangleIcon className="size-3" data-slot="copy-failed-icon" />
      ) : (
        <CopyIcon className="size-3" data-slot="copy-idle-icon" />
      )}
    </Button>
  );
}

function renderCodeLine(line: string, tokens?: HighlightedCodeToken[]) {
  if (tokens && tokens.length > 0) {
    return tokens.map((token, index) => (
      <span
        data-slot="code-block-token"
        key={`${index}:${token.content}`}
        style={codeTokenStyle(token)}
      >
        {token.content}
      </span>
    ));
  }

  return line.length > 0 ? line : EMPTY_LINE;
}

function codeTokenStyle(token: HighlightedCodeToken): React.CSSProperties | undefined {
  const style: React.CSSProperties = {};
  if (token.color) style.color = token.color;
  if (token.fontStyle) style.fontStyle = token.fontStyle;
  if (token.fontWeight) style.fontWeight = token.fontWeight;
  if (token.textDecorationLine) style.textDecorationLine = token.textDecorationLine;

  return Object.keys(style).length > 0 ? style : undefined;
}

function shouldRenderPrompt(line: string): boolean {
  if (line.length === 0) return false;
  if (/^\s/.test(line)) return false;
  if (line.startsWith("#")) return false;
  return true;
}

export { CodeBlock, CopyIconButton };
