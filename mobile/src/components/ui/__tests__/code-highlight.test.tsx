// Invariant: highlighted code keeps its exact text line by line, unknown code stays plain, and
// repeated or growing code does not repeat the work. Owning layer: the shared mobile components.
import { act, render, screen } from "@testing-library/react-native";

import { CodeBlock } from "../code-block";
import { CODE_CACHE_LIMIT, highlightCode, MAX_COLORED_LINES } from "../code-highlight";

const SNIPPETS = {
  ts: 'const a: Row = { id: "x\\n" };\n\n// Done\nexport default a;',
  tsx: 'return (\n  <Text tone="muted">\n    Hello {name}\n  </Text>\n);',
  js: "module.exports = { read, a: /x+/g };",
  jsx: "const a = <Row {...props} />;",
  json: '{ "count": 3, "ok": true }',
  go: "func (s *Store) Read(id string) error {\n\treturn nil\n}",
  python: '@dataclass\nclass A:\n    """One\n    row."""\n    id: str = None',
  bash: '#!/bin/sh\nif [ -z "$1" ]; then exit 1; fi',
  yaml: "on:\n  push: [main]\n  retries: 3",
  toml: '[server]\nport = 8080\nhosts = ["a"]',
  sql: "SELECT id FROM sessions WHERE turns > 10;",
  css: ".row > a:hover { margin: 0 4px; color: #fff }",
  html: '<a href="x">Open &amp; read</a>\n<script>const a = 1;</script>',
  markdown: "# Title\n\nSome **bold** text and `code`.",
  diff: "@@ -1 +1 @@\n-const a = 1;\n+const a = 2;\n export {};",
  rust: "pub fn new(limit: usize) -> Self { Self { limit } }",
  swift: 'guard let row = rows["a"] else { return nil }',
  kotlin: "data class Session(val id: String)",
  java: "public final class Cache<T> extends Store<T> {}",
};

const textOf = (lines: ReturnType<typeof highlightCode>) =>
  lines.map(line => line.map(part => part.text).join(""));
const colorsOf = (lines: ReturnType<typeof highlightCode>) =>
  new Set(lines.flat().map(part => part.color));

describe("highlightCode", () => {
  it.each(Object.entries(SNIPPETS))(
    "Should color %s and keep the text of each line",
    (name, code) => {
      const lines = highlightCode(code, name, "light");
      expect(textOf(lines)).toEqual(code.split("\n"));
      expect(colorsOf(lines).size).toBeGreaterThan(1);
      expect(colorsOf(lines)).not.toContain(undefined);
    }
  );

  it("Should give one token that spans lines the same color on each line", () => {
    const [first, second] = highlightCode("/* one\n two */", "go", "light");
    expect(second?.[0]?.color).toBe(first?.[0]?.color);
  });

  it("Should leave the code of a fence in Markdown source as text", () => {
    const [text] = highlightCode("Some text", "md", "light");
    const lines = highlightCode("```go\nfunc a() {}\n```", "md", "light");
    expect(lines[1]).toEqual([{ text: "func a() {}", color: text?.[0]?.color }]);
  });

  it("Should find the language of a fence label and of a file path", () => {
    const code = "const a = 1;";
    const expected = highlightCode(code, "ts", "light");
    expect(highlightCode(code, 'ts title="a"', "light")).toEqual(expected);
    expect(highlightCode(code, "src/My App/a.ts", "light")).toEqual(expected);
  });

  it("Should use other colors in the dark scheme", () => {
    const code = "const a = 1;";
    expect(highlightCode(code, "ts", "dark")).not.toEqual(highlightCode(code, "ts", "light"));
  });

  it.each([undefined, "", "Output", "constructor"])("Should keep language %p plain", language => {
    expect(highlightCode("const a = 1;\r\n\r\nb", language, "light")).toEqual([
      [{ text: "const a = 1;" }],
      [],
      [{ text: "b" }],
    ]);
  });

  it("Should keep code over the line limit plain", () => {
    const code = (count: number) => Array.from({ length: count }, () => "let a;").join("\n");
    expect(colorsOf(highlightCode(code(MAX_COLORED_LINES), "ts", "light"))).not.toContain(
      undefined
    );
    expect(colorsOf(highlightCode(code(MAX_COLORED_LINES + 1), "ts", "light"))).toEqual(
      new Set([undefined])
    );
  });

  it("Should reuse a result until newer results fill the cache", () => {
    const read = (value: number) => highlightCode(`let cached = ${value};`, "ts", "light");
    const kept = read(0);
    const dropped = read(1);
    for (let value = 2; value < CODE_CACHE_LIMIT; value += 1) read(value);

    // The read of the first result makes the second one the oldest.
    expect(read(0)).toBe(kept);
    read(CODE_CACHE_LIMIT);
    expect(read(0)).toBe(kept);
    expect(read(1)).not.toBe(dropped);
  });
});

describe("CodeBlock", () => {
  beforeEach(() => jest.useFakeTimers());
  afterEach(() => jest.useRealTimers());

  it("Should add plain text while the code grows and color it when it settles", async () => {
    await render(<CodeBlock language="ts" code="const a = 1;" />);
    expect(screen.getAllByText("const")).toHaveLength(1);

    const grown = "const a = 1;\nconst b = 2;";
    await screen.rerender(<CodeBlock language="ts" code={grown} />);
    expect(screen.getByText(grown)).toBeTruthy();
    expect(screen.getAllByText("const")).toHaveLength(1);

    await act(async () => jest.runOnlyPendingTimers());
    expect(screen.getAllByText("const")).toHaveLength(2);
  });

  it("Should color other code in the same place at once", async () => {
    await render(<CodeBlock language="ts" code="const a = 1;" />);
    await screen.rerender(<CodeBlock language="ts" code="return b;" />);
    expect(screen.getByText("return")).toBeTruthy();
  });
});
