/** The part of Prism that the highlighter calls. */
export interface PrismToken {
  type: string;
  content: PrismStream;
  alias?: string | string[] | null;
}
export type PrismStream = string | PrismToken | (string | PrismToken)[];
type PrismGrammar = Record<string, unknown>;

interface PrismCore {
  languages: Record<string, PrismGrammar | undefined>;
  tokenize: (code: string, grammar: PrismGrammar) => (string | PrismToken)[];
  hooks: { run: (name: string, env: object) => void };
}

/** Each accepted name, alias, and file extension, with its Prism grammar. */
const GRAMMARS = new Map<string, string>(
  Object.entries({
    typescript: "typescript ts mts cts",
    tsx: "tsx",
    javascript: "javascript js mjs cjs",
    jsx: "jsx",
    json: "json jsonc",
    go: "go golang",
    python: "python py",
    bash: "bash sh shell zsh",
    yaml: "yaml yml",
    toml: "toml",
    sql: "sql",
    css: "css",
    markup: "html htm",
    markdown: "markdown md",
    diff: "diff patch",
    rust: "rust rs",
    swift: "swift",
    kotlin: "kotlin kt kts",
    java: "java",
  }).flatMap(([grammar, names]) => names.split(" ").map(name => [name, grammar] as const))
);

const extension = (name: string) => name.slice(name.lastIndexOf(".") + 1);

/** Finds the grammar for a language name, a fence label such as `ts title="a"`, or a file path. */
export function findGrammar(language: string | undefined): string | undefined {
  const name = language?.trim().toLowerCase() ?? "";
  const [word = ""] = name.split(/\s/);
  return GRAMMARS.get(extension(word)) ?? GRAMMARS.get(extension(name));
}

let prism: PrismCore | undefined;

/**
 * Loads Prism on the first highlight, so an app start does not pay for it. The grammars extend
 * each other: the order matters.
 */
function loadPrism(): PrismCore {
  // Prism reads these flags from the global object. They stop its page scan and worker listener.
  Object.assign(globalThis, { Prism: { manual: true, disableWorkerMessageHandler: true } });
  const core = require("prismjs/components/prism-core") as PrismCore;
  require("prismjs/components/prism-markup");
  require("prismjs/components/prism-css");
  // Numbers, units, and the parts of a selector.
  require("prismjs/components/prism-css-extras");
  require("prismjs/components/prism-clike");
  require("prismjs/components/prism-javascript");
  require("prismjs/components/prism-jsx");
  require("prismjs/components/prism-typescript");
  require("prismjs/components/prism-tsx");
  require("prismjs/components/prism-json");
  require("prismjs/components/prism-go");
  require("prismjs/components/prism-python");
  require("prismjs/components/prism-bash");
  require("prismjs/components/prism-yaml");
  require("prismjs/components/prism-toml");
  require("prismjs/components/prism-sql");
  require("prismjs/components/prism-markdown");
  require("prismjs/components/prism-diff");
  require("prismjs/components/prism-rust");
  require("prismjs/components/prism-swift");
  require("prismjs/components/prism-kotlin");
  require("prismjs/components/prism-java");
  return core;
}

/** Splits code into Prism tokens. `language` is a result of `findGrammar`. */
export function tokenize(code: string, language: string): PrismStream {
  prism ??= loadPrism();
  const grammar = prism.languages[language];
  if (!grammar) return code;
  const env = { code, grammar, language, tokens: prism.tokenize(code, grammar) };
  // The JSX grammar separates text from code in this hook.
  prism.hooks.run("after-tokenize", env);
  return env.tokens;
}
