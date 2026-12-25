import { growMarkdown, markdownText, parseMarkdown, type MarkdownParse } from "../markdown-model";

const text = (value: string) => ({ type: "text", text: value });

describe("parseMarkdown", () => {
  it("Should keep the marks, links, and entities of a paragraph", () => {
    expect(parseMarkdown("Run **make** with `a && b` in [docs](https://compozy.com) & go")).toEqual(
      [
        {
          type: "paragraph",
          children: [
            text("Run "),
            { type: "strong", children: [text("make")] },
            text(" with "),
            { type: "code", text: "a && b" },
            text(" in "),
            { type: "link", href: "https://compozy.com", children: [text("docs")] },
            text(" & go"),
          ],
        },
      ]
    );
  });

  it("Should keep a link only when the phone can open its address", () => {
    const [block] = parseMarkdown(
      "See [the **client**](src/client.go:136), [](docs/a.md), and <ana@example.com>"
    );
    expect(block).toEqual({
      type: "paragraph",
      children: [
        text("See "),
        { type: "code", text: "the client" },
        text(", "),
        { type: "code", text: "docs/a.md" },
        text(", and "),
        { type: "link", href: "mailto:ana@example.com", children: [text("ana@example.com")] },
      ],
    });
  });

  it("Should keep the checked state of task items and the start of ordered lists", () => {
    expect(parseMarkdown("- [x] Done\n- [ ] Open")).toMatchObject([
      { type: "list", ordered: false, items: [{ checked: true }, { checked: false }] },
    ]);
    expect(parseMarkdown("3. Third\n4. Fourth")).toMatchObject([
      { type: "list", ordered: true, start: 3 },
    ]);
  });

  it("Should read the columns, alignment, and cells of a table", () => {
    expect(parseMarkdown("| Name | Tests |\n| --- | --: |\n| **a** | 2 |")).toEqual([
      {
        type: "table",
        columns: [
          { align: "left", header: [text("Name")] },
          { align: "right", header: [text("Tests")] },
        ],
        rows: [[[{ type: "strong", children: [text("a")] }], [text("2")]]],
      },
    ]);
  });

  it("Should keep the source of an unreadable table and of raw HTML", () => {
    const table = "| a | b |\n| 1 | 2 |";
    expect(parseMarkdown(table)).toEqual([{ type: "paragraph", children: [text(table)] }]);
    expect(parseMarkdown("<script>alert(1)</script>")).toEqual([
      { type: "code", code: "<script>alert(1)</script>" },
    ]);
  });

  it("Should join the lines of a paragraph and keep a hard break", () => {
    expect(parseMarkdown("before the\ncapture  \nevent")).toEqual([
      {
        type: "paragraph",
        children: [text("before the capture"), { type: "break" }, text("event")],
      },
    ]);
  });

  it("Should show the alt text of an image and never its address", () => {
    const blocks = parseMarkdown("![Build chart](https://example.com/track.png)");
    expect(blocks).toEqual([{ type: "paragraph", children: [text("Build chart")] }]);
  });

  it("Should keep an unclosed code fence as code while a reply streams", () => {
    expect(parseMarkdown("```ts\nconst a = 1;")).toEqual([
      { type: "code", code: "const a = 1;", language: "ts" },
    ]);
  });
});

describe("growMarkdown", () => {
  const REPLY = `
# Result

The replay **fails** for [three] partners.
It joins this line.

Setext title
---

1. First

2. Second
   - nested *item*

     with a paragraph

   - [x] done
10. Tenth

* star

**bold** and not a star item

- a list

    continued text

plain text ends the list
- a new list
---

\`\`\`tsx
- not a list

const a = <b>one</b>;

# not a title
\`\`\`

~~~
<pre>

| no | table |
~~~

| Name | Count |
| --- | --: |
| a | 1 |
| b | 2 |

> quote
lazy line
>
> - inside
>
> \`\`\`
> code

> second quote

    indented code

    more code

2) other marker

3) next
   \t
3

***

| not | a table |

The end with <kbd>K</kbd> and https://compozy.com
`;
  const LINKED =
    "See [docs] first.\n\nThen **wait**.\n\n- item\n\n[docs]: https://compozy.com\n\nEnd.\n";
  const HTML =
    "Intro.\n\n<!-- a\n\nb -->\n\nText.\n\n<div>\n\n- item\n\n</div>\n\n<pre>\n\n# raw\n\n</pre>\n\nEnd.\n";
  const LINK_TAG =
    "Go <a href=x> here.\n\nThen https://compozy.com now.\n\nThe </a> end.\n\nLast.\n";
  const LINE_ENDS = "One\r\n\r\n- a\r\n\r\n- b\r\rtwo\r\n\r\nthree\r\n";

  it.each([
    ["a long reply", 1, REPLY],
    ["a long reply that comes in pieces", 7, REPLY],
    ["link definitions", 1, LINKED],
    ["raw HTML", 1, HTML],
    ["an open link tag", 1, LINK_TAG],
    ["other line ends", 1, LINE_ENDS],
    ["all of them", 5, [REPLY, HTML, LINK_TAG, LINKED].join("\n")],
  ])("Should equal the full parse at each length of %s", (_name, step, text) => {
    let parse: MarkdownParse | null = null;
    for (let end = 0; end <= text.length; end += step) {
      const source = text.slice(0, end);
      parse = growMarkdown(parse, source);
      expect({ source, blocks: parse.blocks }).toEqual({ source, blocks: parseMarkdown(source) });
    }
  });

  it("Should keep the finished blocks while the last block grows", () => {
    const before = growMarkdown(null, "# Title\n\n- one\n- two\n\nThe answer\nis");
    const after = growMarkdown(before, `${before.source} long.\n\nNext`);
    expect(after.blocks).toHaveLength(4);
    expect(after.blocks[0]).toBe(before.blocks[0]);
    expect(after.blocks[1]).toBe(before.blocks[1]);
    expect(after.blocks[2]).not.toBe(before.blocks[2]);
  });

  it("Should parse a text that does not extend the last one", () => {
    const before = growMarkdown(null, "One\n\nTwo\n\nThree\n");
    for (const source of ["One\n\nTwo", "Other\n\nTwo\n\nThree\n", ""]) {
      expect(growMarkdown(before, source).blocks).toEqual(parseMarkdown(source));
    }
  });
});

describe("markdownText", () => {
  it("Should give one line of text without marks", () => {
    expect(
      markdownText("Work in **three** steps.\n\n1. Read `import.go`\n2. Ask [Norte](https://x.com)")
    ).toBe("Work in three steps. Read import.go Ask Norte");
  });
});
