import mermaid from "mermaid";
import { beforeAll, describe, expect, it } from "vitest";

import { MERMAID_LABEL_MARKUP, mermaidLoadsExternalResources } from "../mermaid-external-resources";

// Invariant: no diagram that Mermaid can parse makes the browser contact another host. Mermaid's own
// parser runs here, so a new release that moves an address to another record fails this suite. The
// session transcript E2E owns the requests of a real browser.
async function loadsExternalResources(code: string): Promise<boolean> {
  const { config } = await mermaid.mermaidAPI.parse(code);
  return mermaidLoadsExternalResources(await mermaid.mermaidAPI.getDiagramFromText(code), config);
}

describe("mermaidLoadsExternalResources", () => {
  beforeAll(() => {
    mermaid.initialize({
      startOnLoad: false,
      securityLevel: "strict",
      htmlLabels: false,
      dompurifyConfig: MERMAID_LABEL_MARKUP,
    });
  });

  it.each([
    ["a flowchart image", 'flowchart LR\n A@{ img: "https://remote.invalid/a.png" }'],
    ["a swimlane image", 'swimlane-beta\n A@{ img: "https://remote.invalid/a.png" }'],
    [
      "a sequence icon",
      'sequenceDiagram\n participant A\n properties A: {"icon": "https://remote.invalid/a.png"}\n A->>A: hi',
    ],
    ["a node style", "stateDiagram-v2\n s1 --> s2\n style s1 mask:url(//remote.invalid/a)"],
    [
      "a class with CSS escapes",
      "stateDiagram-v2\n s1 --> s2\n classDef x mask:u\\72l(//remote.invalid/a)\n class s1 x",
    ],
    [
      "a style with a CSS comment",
      "stateDiagram-v2\n s1 --> s2\n style s1 mask:u/**/rl(//remote.invalid/a)",
    ],
    [
      "a style with a separator that the diagram drops",
      "stateDiagram-v2\n s1 --> s2\n style s1 mask:u;rl(//remote.invalid/a)",
    ],
    [
      "an image set",
      'stateDiagram-v2\n s1 --> s2\n style s1 mask:image-set("//remote.invalid/a" 1x)',
    ],
    [
      "an address behind a control character",
      'stateDiagram-v2\n s1 --> s2\n style s1 mask:url("\u0001https://remote.invalid/a")',
    ],
    [
      "label markup with a control character entity",
      `sequenceDiagram\n A->>B: $$x$$ <b style='background:url("&#1;//remote.invalid/a")'>x</b>`,
    ],
    ["a sequence background", "sequenceDiagram\n rect url(//remote.invalid/a)\n A->>B: x\n end"],
    [
      "a gantt marker",
      "gantt\n dateFormat YYYY-MM-DD\n todayMarker mask:url(//remote.invalid/a)\n section S\n T :a1, 2024-01-01, 900d",
    ],
    [
      "label markup with an entity",
      'sequenceDiagram\n A->>B: $$x$$ <b style="background:u&#114l(//remote.invalid/a)">x</b>',
    ],
    [
      "a stylesheet in the frontmatter",
      '---\nconfig:\n  themeCSS: ".x{background:url(//remote.invalid/a)}"\n---\nflowchart LR\n A-->B',
    ],
    [
      "a font in a directive",
      '%%{init:{"sequence":{"actorFontFamily":"x;background:url(//remote.invalid/a)"}}}%%\nsequenceDiagram\n A->>B: x',
    ],
  ])("Should refuse %s", async (_name, code) => {
    await expect(loadsExternalResources(code)).resolves.toBe(true);
  });

  it.each([
    [
      "an address in a label",
      'flowchart LR\n A["https://api.example.com/v1"] --> B["curl(https://example.com)"]',
    ],
    ["a relative CSS address in a label", 'flowchart LR\n A["url(logo.png)"] --> B'],
    [
      "a method with the name of a CSS function",
      "classDiagram\n class Link {\n +url(path: string) string\n +src() string\n }",
    ],
    [
      "an icon that the diagram defines",
      'sequenceDiagram\n participant A\n properties A: {"icon": "@box"}\n A->>A: hi',
    ],
    ["a local style", "flowchart LR\n A --> B\n style A fill:#f96,stroke:#333"],
    ["a link", 'flowchart LR\n A --> B\n click A "https://example.com/a"'],
  ])("Should draw %s", async (_name, code) => {
    await expect(loadsExternalResources(code)).resolves.toBe(false);
  });
});
