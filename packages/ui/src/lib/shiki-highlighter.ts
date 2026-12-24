import vitesseDark from "@shikijs/themes/vitesse-dark";
import vitesseLight from "@shikijs/themes/vitesse-light";
import {
  createHighlighterCore,
  type HighlighterCore,
  type LanguageRegistration,
  type ThemedToken,
  type TokensResult,
} from "shiki/core";
import { createJavaScriptRegexEngine } from "shiki/engine/javascript";

import { codeHighlightCache } from "./code-highlight-cache";
import {
  normalizeCompozyCodeLanguage,
  resolveCompozyCodeThemeName,
  type CompozyCodeLanguage,
  type CompozyCodeThemeName,
  type CodeBlockResolvedTheme,
} from "./code-theme";

const FONT_STYLE_ITALIC = 1;
const FONT_STYLE_BOLD = 2;
const FONT_STYLE_UNDERLINE = 4;
const FONT_STYLE_STRIKETHROUGH = 8;

const LINE_TIME_LIMIT_MS = 1_000;

type LanguageModule = { default: LanguageRegistration[] };
type LanguageLoader = () => Promise<LanguageModule>;

const languageLoaders: Record<CompozyCodeLanguage, LanguageLoader> = {
  bash: () => import("@shikijs/langs/sh"),
  css: () => import("@shikijs/langs/css"),
  diff: () => import("@shikijs/langs/diff"),
  go: () => import("@shikijs/langs/go"),
  html: () => import("@shikijs/langs/html"),
  javascript: () => import("@shikijs/langs/javascript"),
  json: () => import("@shikijs/langs/json"),
  jsx: () => import("@shikijs/langs/jsx"),
  markdown: () => import("@shikijs/langs/markdown"),
  python: () => import("@shikijs/langs/python"),
  sql: () => import("@shikijs/langs/sql"),
  toml: () => import("@shikijs/langs/toml"),
  tsx: () => import("@shikijs/langs/tsx"),
  typescript: () => import("@shikijs/langs/typescript"),
  yaml: () => import("@shikijs/langs/yaml"),
};

const loadedLanguages = new Set<CompozyCodeLanguage>();
const languageLoads = new Map<CompozyCodeLanguage, Promise<void>>();
const languageGrammars = new Map<CompozyCodeLanguage, Grammar>();

type Grammar = ReturnType<HighlighterCore["getLanguage"]>;

export interface HighlightedCodeToken {
  color?: string;
  content: string;
  fontStyle?: "italic";
  fontWeight?: "bold";
  textDecorationLine?: "line-through" | "underline" | "underline line-through";
}

export interface HighlightedCodeLine {
  lineNumber: number;
  tokens: HighlightedCodeToken[];
}

export interface HighlightedCodeResult {
  /** The cache revision this pass belongs to, or null when a line may have hit the time limit. */
  cacheRevision: number | null;
  language: CompozyCodeLanguage;
  lines: HighlightedCodeLine[];
  themeName: CompozyCodeThemeName;
}

/** The lines of a block that end in a newline. More text after them cannot change their tokens. */
interface CompletedCode {
  grammar: Grammar;
  /** Where the tokenizer stopped; `undefined` before the first completed line. */
  grammarState: TokensResult["grammarState"];
  lines: HighlightedCodeLine[];
  text: string;
  themeName: CompozyCodeThemeName;
}

/** What one growing block keeps between passes, so each pass tokenizes only its new text. */
export interface CodeHighlightStream {
  completed: CompletedCode | null;
}

export interface HighlightCompozyCodeOptions {
  code: string;
  language?: string | null;
  /** Continues from the previous pass of the same block and records this one. */
  stream?: CodeHighlightStream;
  theme: CodeBlockResolvedTheme;
}

const highlighterPromise = createHighlighterCore({
  engine: createJavaScriptRegexEngine(),
  themes: [vitesseLight, vitesseDark],
  langs: [],
  warnings: false,
});

export async function highlightCompozyCode({
  code,
  language,
  stream = { completed: null },
  theme,
}: HighlightCompozyCodeOptions): Promise<HighlightedCodeResult | null> {
  const normalizedLanguage = normalizeCompozyCodeLanguage(language);
  if (!normalizedLanguage) return null;

  const highlighter = await highlighterPromise;
  await ensureLanguage(highlighter, normalizedLanguage);
  const themeName = resolveCompozyCodeThemeName(theme);

  const cacheRevision = codeHighlightCache.revision(normalizedLanguage);
  const pass = highlightAfterCompleted(highlighter, code, normalizedLanguage, themeName, stream);

  return {
    cacheRevision: pass.hitTimeLimit ? null : cacheRevision,
    language: normalizedLanguage,
    themeName,
    lines: pass.lines,
  };
}

function highlightAfterCompleted(
  highlighter: HighlighterCore,
  code: string,
  language: CompozyCodeLanguage,
  themeName: CompozyCodeThemeName,
  stream: CodeHighlightStream
): { hitTimeLimit: boolean; lines: HighlightedCodeLine[] } {
  const startedAt = Date.now();
  // The tokenizer gives up on a line that takes longer than the limit and does not report it. Its
  // tokens and its state are then partial, so nothing from a pass this slow may be kept.
  const hitTimeLimit = () => Date.now() - startedAt >= LINE_TIME_LIMIT_MS;
  const tokenize = (text: string, from: CompletedCode) => {
    const result = highlighter.codeToTokens(text, {
      lang: language,
      theme: themeName,
      grammarState: from.grammarState,
      tokenizeTimeLimit: LINE_TIME_LIMIT_MS,
      tokenizeMaxLineLength: 20_000,
    });
    const lines = result.tokens.map((tokens, index) => ({
      lineNumber: from.lines.length + index + 1,
      tokens: tokens.map(toHighlightedCodeToken),
    }));
    return { grammarState: result.grammarState, lines };
  };

  // Loading a language rebuilds each grammar that embeds it. A state points into the old rules, so
  // it belongs to one grammar object and not to a language name.
  const grammar = highlighter.getLanguage(language);
  const previous = stream.completed;
  let completed: CompletedCode =
    previous?.grammar === grammar &&
    previous.themeName === themeName &&
    code.startsWith(previous.text)
      ? previous
      : { grammar, grammarState: undefined, lines: [], text: "", themeName };

  const completedLength = code.lastIndexOf("\n") + 1;
  if (completedLength > completed.text.length) {
    // Without its last line end: that would add an empty line, which the tail provides.
    const added = tokenize(
      code.slice(completed.text.length, completedLength).replace(/\r?\n$/, ""),
      completed
    );
    completed = {
      ...completed,
      grammarState: added.grammarState,
      lines: [...completed.lines, ...added.lines],
      text: code.slice(0, completedLength),
    };
  }
  if (!hitTimeLimit()) stream.completed = completed;
  const tail = tokenize(code.slice(completedLength), completed);
  return { hitTimeLimit: hitTimeLimit(), lines: [...completed.lines, ...tail.lines] };
}

async function ensureLanguage(
  highlighter: HighlighterCore,
  language: CompozyCodeLanguage
): Promise<void> {
  if (loadedLanguages.has(language)) return;

  const activeLoad = languageLoads.get(language);
  if (activeLoad) return activeLoad;

  const load = languageLoaders[language]()
    .then(module => highlighter.loadLanguage(module.default))
    .then(() => {
      loadedLanguages.add(language);
      forgetRebuiltGrammars(highlighter);
    })
    .finally(() => {
      languageLoads.delete(language);
    });
  languageLoads.set(language, load);
  return load;
}

/** A result from before its grammar was rebuilt lacks the colors of the language now embedded. */
function forgetRebuiltGrammars(highlighter: HighlighterCore): void {
  for (const language of loadedLanguages) {
    const grammar = highlighter.getLanguage(language);
    const previous = languageGrammars.get(language);
    if (previous && previous !== grammar) codeHighlightCache.removeLanguage(language);
    languageGrammars.set(language, grammar);
  }
}

function toHighlightedCodeToken(token: ThemedToken): HighlightedCodeToken {
  const decorations: Array<"line-through" | "underline"> = [];
  const fontStyle = token.fontStyle ?? 0;
  if (fontStyle & FONT_STYLE_UNDERLINE) decorations.push("underline");
  if (fontStyle & FONT_STYLE_STRIKETHROUGH) decorations.push("line-through");

  return {
    content: token.content,
    color: token.color,
    fontStyle: fontStyle & FONT_STYLE_ITALIC ? "italic" : undefined,
    fontWeight: fontStyle & FONT_STYLE_BOLD ? "bold" : undefined,
    textDecorationLine: toTextDecorationLine(decorations),
  };
}

function toTextDecorationLine(
  decorations: Array<"line-through" | "underline">
): HighlightedCodeToken["textDecorationLine"] {
  const hasUnderline = decorations.includes("underline");
  const hasLineThrough = decorations.includes("line-through");
  if (hasUnderline && hasLineThrough) return "underline line-through";
  if (hasUnderline) return "underline";
  if (hasLineThrough) return "line-through";
  return undefined;
}
