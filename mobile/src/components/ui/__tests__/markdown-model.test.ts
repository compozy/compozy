import { markdownText, parseMarkdown } from "../markdown-model";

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

describe("markdownText", () => {
  it("Should give one line of text without marks", () => {
    expect(
      markdownText("Work in **three** steps.\n\n1. Read `import.go`\n2. Ask [Norte](https://x.com)")
    ).toBe("Work in three steps. Read import.go Ask Norte");
  });
});
