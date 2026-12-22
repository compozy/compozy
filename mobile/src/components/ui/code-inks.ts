import type { CodeInk } from "@/theme/code-colors";

import type { PrismToken } from "./code-grammar";

/** How one language differs from `TYPE_INK`. */
interface LanguageInks {
  /** Code that Prism gives no type: names in most languages. */
  text: CodeInk;
  /** Untyped names that start with a capital letter, where the language gives them a meaning. */
  capital?: CodeInk;
  /** By token type, or by outer and inner type: `tag class-name`. */
  types?: Record<string, CodeInk>;
  /** Exact words, in a string with spaces between them. */
  words?: Partial<Record<CodeInk, string>>;
}

/** The ink of a Prism token type. The web theme names scopes in another way: see `code-colors.ts`. */
const TYPE_INK: Record<string, CodeInk> = {
  comment: "comment",
  prolog: "comment",
  cdata: "comment",
  shebang: "comment",
  punctuation: "punctuation",
  "attr-equals": "punctuation",
  operator: "storage",
  keyword: "keyword",
  boolean: "keyword",
  null: "keyword",
  nil: "keyword",
  important: "keyword",
  rule: "keyword",
  "doctype-tag": "keyword",
  tag: "keyword",
  "interpolation-punctuation": "keyword",
  number: "number",
  string: "string",
  char: "string",
  "template-string": "string",
  "string-literal": "string",
  "string-interpolation": "string",
  "attr-value": "string",
  "template-punctuation": "quote",
  function: "function",
  "class-name": "type",
  "type-definition": "type",
  builtin: "type",
  constant: "constant",
  symbol: "type",
  namespace: "text",
  annotation: "storage",
  attribute: "storage",
  decorator: "function",
  property: "property",
  "attr-name": "variable",
  name: "variable",
  spread: "variable",
  parameter: "variable",
  variable: "variable",
  entity: "constant",
  regex: "regex",
  "regex-delimiter": "quote",
  "regex-flags": "keyword",
  "plain-text": "text",
};

const SCRIPT: LanguageInks = {
  text: "variable",
  capital: "type",
  types: {
    constant: "variable",
    "class-name operator": "punctuation",
    "tag class-name": "property",
  },
  words: {
    storage:
      "const let var function class interface type enum namespace declare extends implements async static readonly private public protected abstract override new delete typeof instanceof keyof infer is in of get set null undefined constructor object",
    constant: "this super",
    type: "void",
    variable: "console",
  },
};

const STYLES: LanguageInks = {
  text: "constant",
  types: {
    selector: "keyword",
    class: "variable",
    id: "variable",
    "pseudo-class": "variable",
    "pseudo-element": "variable",
    combinator: "storage",
    atrule: "text",
    function: "property",
    url: "string",
    unit: "storage",
    hexcode: "constant",
    "attribute operator": "storage",
  },
  words: { storage: "and or not only" },
};

const LANGUAGE_INKS: Record<string, LanguageInks> = {
  typescript: SCRIPT,
  tsx: SCRIPT,
  javascript: SCRIPT,
  jsx: SCRIPT,
  css: STYLES,
  go: {
    text: "variable",
    capital: "type",
    types: { builtin: "storage", char: "constant" },
    words: { storage: "nil" },
  },
  python: {
    text: "text",
    types: { builtin: "property" },
    words: {
      storage: "class def async lambda is and or not",
      constant: "self cls",
      property: "print",
    },
  },
  bash: {
    text: "string",
    types: {
      builtin: "property",
      parameter: "constant",
      "file-descriptor": "storage",
      "string variable": "string",
    },
    words: {
      storage: "export local declare readonly",
      keyword: "return",
      punctuation: "&& || ;",
    },
  },
  yaml: { text: "string", types: { key: "property", important: "variable", null: "storage" } },
  toml: { text: "text", types: { key: "variable", table: "function", date: "constant" } },
  sql: {
    text: "text",
    types: { function: "property", punctuation: "text" },
    words: {
      keyword: "NOT AND OR IS IN LIKE BETWEEN",
      storage:
        "TEXT PRIMARY KEY INTEGER INT BIGINT DEFAULT TIMESTAMP BOOLEAN VARCHAR REFERENCES UNIQUE",
    },
  },
  markdown: {
    text: "text",
    types: {
      title: "heading",
      code: "text",
      "code-snippet": "text",
      blockquote: "punctuation",
      list: "constant",
      hr: "range",
      "url content": "string",
      url: "link",
      bold: "text",
      italic: "text",
      strike: "text",
    },
  },
  diff: {
    text: "text",
    types: { coord: "range", inserted: "inserted", deleted: "deleted", unchanged: "text" },
  },
  rust: {
    text: "variable",
    types: { macro: "function", namespace: "function", attribute: "type" },
    words: {
      storage: "pub struct enum trait type let const static mut unsafe",
      constant: "self Self super crate",
      type: "bool char str u8 u16 u32 u64 usize i8 i16 i32 i64 isize f32 f64",
    },
  },
  swift: {
    text: "text",
    types: {
      "interpolation-punctuation": "punctuation",
      constant: "keyword",
      "class-name": "property",
    },
    words: {
      storage:
        "final class init func async throws enum case struct static protocol extension mutating",
      constant: "self Self super",
    },
  },
  kotlin: {
    text: "text",
    capital: "type",
    types: { annotation: "type", punctuation: "text" },
    words: {
      storage:
        "data private public internal protected override suspend null const open abstract sealed inline lateinit",
    },
  },
  java: {
    text: "text",
    types: { "class-name": "text", constant: "text" },
    words: {
      storage:
        "public private protected final static abstract class interface enum extends implements throws int long double float boolean char byte short void",
      constant: "this super",
    },
  },
};

const PLAIN: LanguageInks = { text: "text" };

/** Operators that only join two parts. The web theme draws them as punctuation. */
const JOINERS = new Set(["=", ":", "=>", "->", ":=", "...", "@"]);
const QUOTE = /^["'`]$/;

/** The token types that `words` can change. */
const WORD_TYPES = new Set(["keyword", "builtin", "operator", "boolean"]);
const wordInks = new Map<LanguageInks, Map<string, CodeInk>>();

function wordInk(inks: LanguageInks, word: string): CodeInk | undefined {
  let words = wordInks.get(inks);
  if (!words) {
    words = new Map();
    for (const ink of Object.keys(inks.words ?? {}) as CodeInk[]) {
      for (const entry of inks.words?.[ink]?.split(" ") ?? []) words.set(entry, ink);
    }
    wordInks.set(inks, words);
  }
  return words.get(word);
}

/** The type and the aliases of a token, with the most exact name first. */
const namesOf = ({ type, alias }: PrismToken): string[] =>
  alias ? [type, ...(Array.isArray(alias) ? alias : [alias])] : [type];

/** The rules for code of another language inside a token: a script in HTML, a prop in JSX. */
function embeddedInks(token: PrismToken): LanguageInks | undefined {
  // A fence in Markdown source names its language, but Prism does not split its code.
  if (token.type === "code-block") return undefined;
  const name = namesOf(token).find(entry => entry.startsWith("language-"));
  return name === undefined ? undefined : LANGUAGE_INKS[name.slice("language-".length)];
}

/** Text with one ink. */
export type InkRun = readonly [text: string, ink: CodeInk];

/** A whole string: an optional prefix (`f`, `r`), the quote mark, and the text. */
const QUOTED = /^([a-z]{0,2})("""|'''|["'`])([\s\S]*)\2$/i;
const ESCAPE = /(\\(?:u[\da-f]{4}|x[\da-f]{2}|[^\n]))/i;
const CAPITAL = /(\b[A-Z]\w*)/;

/** Gives inks to the text of a token. `path` holds the tokens around it, with the outer one first. */
export function inkRuns(text: string, path: readonly PrismToken[], language: string): InkRun[] {
  const rules = rulesAt(path, path.length) ?? LANGUAGE_INKS[language] ?? PLAIN;
  const ink = typedInk(text, path, rules);
  if (ink === undefined) {
    return rules.capital
      ? alternate(text, CAPITAL, rules.text, rules.capital)
      : [[text, rules.text]];
  }
  if (ink !== "string" && ink !== "property") return [[text, ink]];

  const [, prefix = "", quote = "", body = text] = QUOTED.exec(text) ?? [];
  const mark: InkRun = [quote, ink === "string" ? "quote" : "property-quote"];
  // The web theme draws an escape such as `\n` in its own color.
  return [[prefix, "storage"], mark, ...alternate(body, ESCAPE, ink, "constant"), mark];
}

/** Splits text on a pattern with one group: the matches get `matched`, the rest gets `ink`. */
function alternate(text: string, pattern: RegExp, ink: CodeInk, matched: CodeInk): InkRun[] {
  return text.split(pattern).map((run, index) => [run, index % 2 === 1 ? matched : ink]);
}

/** The ink of the closest token that has one. Untyped code has none. */
function typedInk(
  text: string,
  path: readonly PrismToken[],
  rules: LanguageInks
): CodeInk | undefined {
  for (let index = path.length - 1; index >= 0; index -= 1) {
    const token = path[index];
    if (!token) continue;
    const names = namesOf(token);
    // Outside this token, the code is in another language.
    if (embeddedInks(token)) return undefined;

    const outer = path[index - 1]?.type ?? "";
    if (names.some(name => WORD_TYPES.has(name))) {
      const ink = wordInk(rules, text);
      if (ink) return ink;
    }
    for (const name of names) {
      const ink = rules.types?.[`${outer} ${name}`] ?? rules.types?.[name] ?? TYPE_INK[name];
      if (ink === "storage" && name === "operator" && JOINERS.has(text)) return "punctuation";
      if ((ink === "punctuation" || ink === "string") && QUOTE.test(text)) return "quote";
      if (ink) return ink;
    }
  }
  return undefined;
}

/** The rules of the closest embedded language around `path[end]`. */
function rulesAt(path: readonly PrismToken[], end: number): LanguageInks | undefined {
  for (let index = end - 1; index >= 0; index -= 1) {
    const token = path[index];
    const rules = token && embeddedInks(token);
    if (rules) return rules;
  }
  return undefined;
}
