import * as React from "react";

import {
  COMPOZY_CODE_DEFAULT_THEME,
  normalizeCompozyCodeLanguage,
  resolveCompozyCodeThemeName,
  type CodeBlockResolvedTheme,
  type CodeBlockThemeMode,
} from "../../../lib/code-theme";
import type { HighlightedCodeLine } from "../../../lib/shiki-highlighter";

export type CodeBlockHighlightState = "plain" | "loading" | "highlighted" | "failed";

interface UseCodeBlockOptions {
  code: string;
  highlightLines?: readonly number[];
  language?: string;
  /** The caller renders lines it highlighted itself (at build time): skip the client highlighter. */
  prerendered?: boolean;
  /** While true, throttle Shiki re-tokenization and retain highlighted prefix lines between ticks. */
  streaming?: boolean;
  themeMode: CodeBlockThemeMode;
  truncateLines?: number;
}

interface CodeHighlightResult {
  code: string;
  codeLines: string[];
  language: string;
  lines: HighlightedCodeLine[] | null;
  state: Exclude<CodeBlockHighlightState, "loading">;
  theme: CodeBlockResolvedTheme;
}

const STREAMING_HIGHLIGHT_DELAY_MS = 150;

export function useCodeBlock({
  code,
  highlightLines,
  language,
  prerendered = false,
  streaming = false,
  themeMode,
  truncateLines,
}: UseCodeBlockOptions) {
  const resolvedTheme = useResolvedCodeTheme(themeMode);
  const resolvedThemeName = resolveCompozyCodeThemeName(resolvedTheme);
  const normalizedLanguage = normalizeCompozyCodeLanguage(language);
  const [highlightResult, setHighlightResult] = React.useState<CodeHighlightResult | null>(null);

  const lines = code.split("\n");
  const seenLines = new Map<string, number>();
  const displayLines = lines.map((line, index) => {
    const count = seenLines.get(line) ?? 0;
    seenLines.set(line, count + 1);
    return { id: `${index + 1}:${line || "blank"}-${count}`, line, lineNumber: index + 1 };
  });
  const highlightedLineNumbers = new Set(
    highlightLines?.filter(line => Number.isInteger(line) && line > 0) ?? []
  );
  const clampedLines =
    typeof truncateLines === "number" && Number.isFinite(truncateLines) && truncateLines > 0
      ? Math.floor(truncateLines)
      : undefined;
  const highlightResultMatches =
    highlightResult?.code === code &&
    highlightResult.language === normalizedLanguage &&
    highlightResult.theme === resolvedTheme;
  const canReuseStreamingPrefix =
    streaming &&
    !highlightResultMatches &&
    highlightResult !== null &&
    highlightResult.lines !== null &&
    highlightResult.language === normalizedLanguage &&
    highlightResult.theme === resolvedTheme;
  const highlightedCode = highlightResultMatches
    ? highlightResult.lines
    : canReuseStreamingPrefix
      ? lines.map((line, index) =>
          highlightResult.codeLines[index] === line
            ? (highlightResult.lines?.[index] ?? { lineNumber: index + 1, tokens: [] })
            : { lineNumber: index + 1, tokens: [] }
        )
      : null;
  const highlightState: CodeBlockHighlightState = prerendered
    ? "highlighted"
    : !normalizedLanguage
      ? "plain"
      : highlightResultMatches
        ? highlightResult.state
        : canReuseStreamingPrefix
          ? "highlighted"
          : "loading";

  React.useEffect(() => {
    if (prerendered || !normalizedLanguage) return undefined;
    let cancelled = false;
    let timer: ReturnType<typeof setTimeout> | null = null;

    const runHighlight = () => {
      void import("../../../lib/shiki-highlighter")
        .then(({ highlightCompozyCode }) =>
          highlightCompozyCode({ code, language: normalizedLanguage, theme: resolvedTheme })
        )
        .then(result => {
          if (cancelled) return;
          if (!result) {
            setHighlightResult({
              code,
              codeLines: code.split("\n"),
              language: normalizedLanguage,
              lines: null,
              state: "plain",
              theme: resolvedTheme,
            });
            return;
          }
          setHighlightResult({
            code,
            codeLines: code.split("\n"),
            language: normalizedLanguage,
            lines: result.lines,
            state: "highlighted",
            theme: resolvedTheme,
          });
        })
        .catch((error: unknown) => {
          if (cancelled) return;
          console.error("Failed to highlight code block", error);
          setHighlightResult({
            code,
            codeLines: code.split("\n"),
            language: normalizedLanguage,
            lines: null,
            state: "failed",
            theme: resolvedTheme,
          });
        });
    };

    if (streaming) {
      timer = setTimeout(runHighlight, STREAMING_HIGHLIGHT_DELAY_MS);
    } else {
      runHighlight();
    }

    return () => {
      cancelled = true;
      if (timer !== null) clearTimeout(timer);
    };
  }, [code, normalizedLanguage, prerendered, resolvedTheme, streaming]);

  return {
    clampedLines,
    displayLines,
    highlightedCode,
    highlightedLineNumbers,
    highlightState,
    normalizedLanguage,
    resolvedThemeName,
  };
}

export function useResolvedCodeTheme(themeMode: CodeBlockThemeMode): CodeBlockResolvedTheme {
  const subscribe = (onStoreChange: () => void) => {
    if (themeMode !== "auto") return () => {};
    return subscribeToCodeTheme(onStoreChange);
  };
  const getSnapshot = () => (themeMode === "auto" ? resolveAutoCodeTheme() : themeMode);
  const getServerSnapshot = () => (themeMode === "auto" ? COMPOZY_CODE_DEFAULT_THEME : themeMode);

  return React.useSyncExternalStore(subscribe, getSnapshot, getServerSnapshot);
}

const codeThemeListeners = new Set<() => void>();
let codeThemeObserver: MutationObserver | null = null;

function notifyCodeThemeListeners() {
  for (const listener of codeThemeListeners) listener();
}

function subscribeToCodeTheme(onStoreChange: () => void): () => void {
  if (typeof MutationObserver === "undefined" || typeof document === "undefined") return () => {};

  codeThemeListeners.add(onStoreChange);
  if (codeThemeObserver === null) {
    codeThemeObserver = new MutationObserver(notifyCodeThemeListeners);
    codeThemeObserver.observe(document.documentElement, {
      attributes: true,
      attributeFilter: ["class"],
    });
    if (document.body) {
      codeThemeObserver.observe(document.body, {
        attributes: true,
        attributeFilter: ["class"],
      });
    }
  }
  return () => {
    codeThemeListeners.delete(onStoreChange);
    if (codeThemeListeners.size === 0 && codeThemeObserver !== null) {
      codeThemeObserver.disconnect();
      codeThemeObserver = null;
    }
  };
}

function resolveAutoCodeTheme(): CodeBlockResolvedTheme {
  if (typeof document === "undefined") return COMPOZY_CODE_DEFAULT_THEME;
  const root = document.documentElement;
  const body = document.body;
  return root.classList.contains("dark") || body?.classList.contains("dark") ? "dark" : "light";
}
