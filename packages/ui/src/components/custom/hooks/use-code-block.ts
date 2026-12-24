import * as React from "react";

import { codeHighlightCache } from "../../../lib/code-highlight-cache";
import {
  COMPOZY_CODE_DEFAULT_THEME,
  normalizeCompozyCodeLanguage,
  resolveCompozyCodeThemeName,
  type CodeBlockResolvedTheme,
  type CodeBlockThemeMode,
} from "../../../lib/code-theme";
import type { CodeHighlightStream, HighlightedCodeLine } from "../../../lib/shiki-highlighter";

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
  /** The cache takes the result only while this is its revision of the language. */
  cacheRevision: number | null;
  code: string;
  codeLines: string[];
  /** The pass ran after the stream ended, so no other pass follows it. */
  final: boolean;
  language: string;
  lines: HighlightedCodeLine[] | null;
  state: Exclude<CodeBlockHighlightState, "loading">;
  theme: CodeBlockResolvedTheme;
}

const STREAMING_HIGHLIGHT_DELAY_MS = 150;

function buildDisplayLines(lines: readonly string[]) {
  const seenLines = new Map<string, number>();
  return lines.map((line, index) => {
    const count = seenLines.get(line) ?? 0;
    seenLines.set(line, count + 1);
    return { id: `${index + 1}:${line || "blank"}-${count}`, line, lineNumber: index + 1 };
  });
}

function parseTruncateLines(truncateLines: number | undefined): number | undefined {
  if (typeof truncateLines !== "number" || !Number.isFinite(truncateLines) || truncateLines <= 0) {
    return undefined;
  }
  return Math.floor(truncateLines);
}

function resolveCodeHighlight(options: {
  code: string;
  highlightResult: CodeHighlightResult | null;
  lines: readonly string[];
  normalizedLanguage: string | null;
  prerendered: boolean;
  resolvedTheme: CodeBlockResolvedTheme;
  streaming: boolean;
}): {
  highlightedCode: HighlightedCodeLine[] | null;
  highlightState: CodeBlockHighlightState;
} {
  const {
    code,
    highlightResult,
    lines,
    normalizedLanguage,
    prerendered,
    resolvedTheme,
    streaming,
  } = options;
  if (prerendered) {
    return { highlightedCode: null, highlightState: "highlighted" };
  }
  if (!normalizedLanguage) {
    return { highlightedCode: null, highlightState: "plain" };
  }
  if (
    highlightResult?.code === code &&
    highlightResult.language === normalizedLanguage &&
    highlightResult.theme === resolvedTheme
  ) {
    return { highlightedCode: highlightResult.lines, highlightState: highlightResult.state };
  }
  if (
    streaming &&
    highlightResult?.lines &&
    highlightResult.language === normalizedLanguage &&
    highlightResult.theme === resolvedTheme
  ) {
    const highlightedCode = lines.map((line, index) =>
      highlightResult.codeLines[index] === line
        ? (highlightResult.lines?.[index] ?? { lineNumber: index + 1, tokens: [] })
        : { lineNumber: index + 1, tokens: [] }
    );
    return { highlightedCode, highlightState: "highlighted" };
  }
  return { highlightedCode: null, highlightState: "loading" };
}

function readCachedHighlight(
  code: string,
  language: string,
  theme: CodeBlockResolvedTheme
): CodeHighlightResult | null {
  const lines = codeHighlightCache.read({ code, language, theme });
  if (!lines) return null;
  return {
    cacheRevision: codeHighlightCache.revision(language),
    code,
    codeLines: code.split("\n"),
    final: true,
    language,
    lines,
    state: "highlighted",
    theme,
  };
}

async function loadCodeHighlight(
  code: string,
  language: string,
  theme: CodeBlockResolvedTheme,
  stream: CodeHighlightStream,
  final: boolean
): Promise<CodeHighlightResult> {
  const cached = readCachedHighlight(code, language, theme);
  if (cached) return cached;
  const codeLines = code.split("\n");
  const block = { cacheRevision: null, code, codeLines, final, language, theme };
  try {
    const { highlightCompozyCode } = await import("../../../lib/shiki-highlighter");
    const result = await highlightCompozyCode({ code, language, stream, theme });
    if (!result) {
      return { ...block, lines: null, state: "plain" };
    }
    const { cacheRevision, lines } = result;
    return { ...block, cacheRevision, lines, state: "highlighted" };
  } catch (error: unknown) {
    console.error("Failed to highlight code block", error);
    return { ...block, lines: null, state: "failed" };
  }
}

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
  // A block that returns to a virtual window shows its colors in the first frame.
  const [highlightResult, setHighlightResult] = React.useState<CodeHighlightResult | null>(() =>
    prerendered || !normalizedLanguage
      ? null
      : readCachedHighlight(code, normalizedLanguage, resolvedTheme)
  );
  const lastHighlightStartRef = React.useRef(0);
  const highlightStreamRef = React.useRef<CodeHighlightStream>({ completed: null });
  const isCurrent =
    highlightResult !== null &&
    highlightResult.code === code &&
    highlightResult.language === normalizedLanguage &&
    highlightResult.theme === resolvedTheme;
  // The text of an open block changes again, so only a settled result is worth keeping.
  const settledResult = isCurrent && !streaming ? highlightResult : null;

  const lines = code.split("\n");
  const displayLines = buildDisplayLines(lines);
  const highlightedLineNumbers = new Set(
    highlightLines?.filter(line => Number.isInteger(line) && line > 0) ?? []
  );
  const clampedLines = parseTruncateLines(truncateLines);
  const { highlightedCode, highlightState } = resolveCodeHighlight({
    code,
    highlightResult,
    lines,
    normalizedLanguage,
    prerendered,
    resolvedTheme,
    streaming,
  });

  React.useEffect(() => {
    if (prerendered || !normalizedLanguage) return undefined;
    // The last pass of a stream can fail, hit the time limit or use a grammar that was rebuilt
    // since. The text does not change again, so such a block gets one final pass.
    const isSettled =
      streaming ||
      highlightResult?.final ||
      highlightResult?.cacheRevision === codeHighlightCache.revision(normalizedLanguage);
    if (isCurrent && isSettled) return undefined;
    let cancelled = false;
    const runHighlight = () => {
      lastHighlightStartRef.current = Date.now();
      const stream = highlightStreamRef.current;
      void loadCodeHighlight(code, normalizedLanguage, resolvedTheme, stream, !streaming).then(
        next => {
          if (!cancelled) setHighlightResult(next);
        }
      );
    };
    if (!streaming) {
      runHighlight();
      return () => {
        cancelled = true;
      };
    }
    const elapsed = Date.now() - lastHighlightStartRef.current;
    const remaining = Math.max(0, STREAMING_HIGHLIGHT_DELAY_MS - elapsed);
    const timer = setTimeout(runHighlight, remaining);
    return () => {
      cancelled = true;
      clearTimeout(timer);
    };
  }, [code, highlightResult, isCurrent, normalizedLanguage, prerendered, resolvedTheme, streaming]);

  React.useEffect(() => {
    if (!settledResult?.lines) return;
    highlightStreamRef.current = { completed: null };
    if (settledResult.cacheRevision !== codeHighlightCache.revision(settledResult.language)) return;
    codeHighlightCache.write(settledResult, settledResult.lines);
  }, [settledResult]);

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
