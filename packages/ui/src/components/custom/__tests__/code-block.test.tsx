import html from "@shikijs/langs/html";
import typescript from "@shikijs/langs/typescript";
import { act, fireEvent, render, waitFor } from "@testing-library/react";
import { createHighlighterCore } from "shiki/core";
import { createJavaScriptRegexEngine } from "shiki/engine/javascript";
import { afterEach, beforeEach, describe, expect, it, onTestFinished, vi } from "vitest";

import { createCodeHighlightCache } from "../../../lib/code-highlight-cache";
import {
  highlightCompozyCode,
  type CodeHighlightStream,
  type HighlightedCodeLine,
} from "../../../lib/shiki-highlighter";
import { codeThemes } from "../../../lib/code-themes";
import { CodeBlock, CopyIconButton } from "../code-block";

const toastMocks = vi.hoisted(() => ({
  error: vi.fn(),
  success: vi.fn(),
}));

vi.mock("sonner", () => ({ toast: toastMocks }));

vi.mock("../../../lib/shiki-highlighter", async importOriginal => {
  const actual = await importOriginal<typeof import("../../../lib/shiki-highlighter")>();
  // Wrapped so a test can count the passes a block runs.
  return { ...actual, highlightCompozyCode: vi.fn(actual.highlightCompozyCode) };
});

function installClipboard() {
  const writeText = vi.fn<(value: string) => Promise<void>>().mockResolvedValue(undefined);
  const descriptor = Object.getOwnPropertyDescriptor(navigator, "clipboard");
  Object.defineProperty(navigator, "clipboard", {
    configurable: true,
    value: { writeText },
  });
  const restore = () => {
    if (descriptor) {
      Object.defineProperty(navigator, "clipboard", descriptor);
    } else {
      Reflect.deleteProperty(navigator as unknown as { clipboard?: unknown }, "clipboard");
    }
  };
  return { writeText, restore };
}

describe("CodeBlock", () => {
  let clipboard: ReturnType<typeof installClipboard>;

  beforeEach(() => {
    clipboard = installClipboard();
    toastMocks.error.mockClear();
    toastMocks.success.mockClear();
  });

  afterEach(() => {
    clipboard.restore();
    vi.useRealTimers();
  });

  it("Should render the provided code inside a <pre><code> wrapper", () => {
    const { container } = render(<CodeBlock code="compozy start" />);
    const pre = container.querySelector<HTMLElement>('[data-slot="code-block-pre"]');
    const code = container.querySelector<HTMLElement>('[data-slot="code-block-code"]');
    expect(pre?.tagName).toBe("PRE");
    expect(code?.tagName).toBe("CODE");
    expect(code?.textContent).toContain("compozy start");
  });

  // KEEP: DESIGN.md §4 — a code block is not a terminal until the caller says so.
  it("Should omit the `$ ` prompt by default", () => {
    const { container } = render(<CodeBlock code="compozy start" />);
    expect(container.querySelector('[data-slot="code-block-prompt"]')).toBeNull();
  });

  it("Should render the `$ ` prompt when showPrompt is true", () => {
    const { container } = render(<CodeBlock code="compozy start" showPrompt />);
    const prompt = container.querySelector<HTMLElement>('[data-slot="code-block-prompt"]');
    expect(prompt).not.toBeNull();
    expect(prompt?.textContent).toBe("$ ");
    expect(prompt?.getAttribute("aria-hidden")).toBe("true");
  });

  it("Should suppress the prompt on continuation and comment lines", () => {
    const code = ["# comment", "compozy status", '    --body \'{"task":"go"}\'', ""].join("\n");
    const { container } = render(<CodeBlock code={code} showPrompt />);
    const prompts = container.querySelectorAll('[data-slot="code-block-prompt"]');
    expect(prompts.length).toBe(1);
  });

  it("Should render the language eyebrow only when the language prop is provided", () => {
    const { container, rerender } = render(<CodeBlock code="compozy start" />);
    expect(container.querySelector('[data-slot="code-block-language"]')).toBeNull();
    rerender(<CodeBlock code="compozy start" language="not-a-language" />);
    const eyebrow = container.querySelector<HTMLElement>('[data-slot="code-block-language"]');
    expect(eyebrow?.textContent).toBe("not-a-language");
  });

  it("Should render a caption when it differs from the syntax language", () => {
    const { container } = render(
      <CodeBlock code="compozy start" language="not-a-language" caption="compozy shell" />
    );
    const eyebrow = container.querySelector<HTMLElement>('[data-slot="code-block-language"]');
    expect(eyebrow?.textContent).toBe("compozy shell");
  });

  it("Should highlight supported languages with the Vitesse dark theme", async () => {
    const { container } = render(
      <CodeBlock
        code="const value: number = 1;"
        language="typescript"
        showPrompt={false}
        themeMode="dark"
      />
    );
    const root = container.querySelector<HTMLElement>('[data-slot="code-block"]');
    expect(root).toHaveAttribute("data-highlight-state", "loading");
    await waitFor(
      () => {
        expect(root).toHaveAttribute("data-highlight-state", "highlighted");
      },
      { timeout: 5_000 }
    );
    expect(root).toHaveAttribute("data-language", "typescript");
    expect(root).toHaveAttribute("data-theme", "vitesse-dark");
    expect(container.querySelectorAll('[data-slot="code-block-token"]').length).toBeGreaterThan(0);
  });

  it("Should render caller-highlighted lines as given and never run the client highlighter", () => {
    const { container } = render(
      <CodeBlock
        code="compozy daemon start"
        language="bash"
        highlighted={
          <code data-testid="prerendered">
            <span style={{ color: "#4d9375" }}>compozy</span> daemon start
          </code>
        }
      />
    );
    const root = container.querySelector<HTMLElement>('[data-slot="code-block"]');
    expect(root).toHaveAttribute("data-highlight-state", "highlighted");
    expect(root).toHaveAttribute("data-language", "bash");
    const pre = container.querySelector('[data-slot="code-block-pre"]');
    expect(pre?.querySelector('[data-testid="prerendered"]')).not.toBeNull();
    expect(pre?.querySelector('[data-slot="code-block-code"]')).toBeNull();
    expect(container.querySelector('[data-slot="code-block-language"]')?.textContent).toBe("bash");
  });

  it("Should normalize language aliases before highlighting", async () => {
    const { container } = render(
      <CodeBlock code="const value = 1;" language="ts" showPrompt={false} themeMode="light" />
    );
    const root = container.querySelector<HTMLElement>('[data-slot="code-block"]');
    await waitFor(
      () => {
        expect(root).toHaveAttribute("data-highlight-state", "highlighted");
      },
      { timeout: 5_000 }
    );
    expect(root).toHaveAttribute("data-language", "typescript");
    expect(root).toHaveAttribute("data-theme", "vitesse-light");
  });

  it("Should render unsupported languages as escaped plain text", () => {
    const code = '<img src=x onerror="alert(1)">';
    const { container } = render(
      <CodeBlock code={code} language="not-a-language" showPrompt={false} />
    );
    const root = container.querySelector<HTMLElement>('[data-slot="code-block"]');
    const codeNode = container.querySelector<HTMLElement>('[data-slot="code-block-code"]');
    expect(root).toHaveAttribute("data-highlight-state", "plain");
    expect(codeNode?.textContent).toContain(code);
    expect(container.querySelector("img")).toBeNull();
    expect(container.querySelector('[data-slot="code-block-token"]')).toBeNull();
  });

  it("Should hide the copy button when copyable is false", () => {
    const { container } = render(<CodeBlock code="compozy start" copyable={false} />);
    expect(container.querySelector('[data-slot="code-block-copy"]')).toBeNull();
  });

  it("Should call navigator.clipboard.writeText with the code when copy is clicked", async () => {
    const { container } = render(<CodeBlock code="compozy status" />);
    const button = container.querySelector<HTMLButtonElement>('[data-slot="code-block-copy"]')!;
    fireEvent.click(button);
    await waitFor(() => {
      expect(clipboard.writeText).toHaveBeenCalledWith("compozy status");
      expect(toastMocks.success).toHaveBeenCalledWith("Copied to clipboard");
    });
  });

  it("Should expose copy failure state when clipboard access fails", async () => {
    clipboard.writeText.mockRejectedValueOnce(new Error("blocked"));
    const { container } = render(<CodeBlock code="compozy start" />);
    const button = container.querySelector<HTMLButtonElement>('[data-slot="code-block-copy"]')!;
    fireEvent.click(button);
    await waitFor(() => {
      expect(button).toHaveAttribute("data-copy-state", "failed");
      expect(toastMocks.error).toHaveBeenCalledWith(
        "Couldn't copy to clipboard",
        expect.anything()
      );
    });
    expect(button.getAttribute("aria-label")).toBe("Copy failed");
    expect(button.querySelector('[data-slot="copy-failed-icon"]')).not.toBeNull();
  });

  it("Should expose copy failure when the Clipboard API is unavailable", async () => {
    Object.defineProperty(navigator, "clipboard", {
      configurable: true,
      value: undefined,
    });
    const { container } = render(<CodeBlock code="compozy start" />);
    const button = container.querySelector<HTMLButtonElement>('[data-slot="code-block-copy"]')!;

    fireEvent.click(button);

    await waitFor(() => {
      expect(button).toHaveAttribute("data-copy-state", "failed");
      expect(toastMocks.error).toHaveBeenCalledWith(
        "Couldn't copy to clipboard",
        expect.anything()
      );
    });
    expect(button).toHaveAttribute("aria-label", "Copy failed");
  });

  it("Should swap to the check icon for 1.5s on copy success, then revert", async () => {
    vi.useFakeTimers();
    const { container } = render(<CodeBlock code="compozy start" />);
    const button = container.querySelector<HTMLButtonElement>('[data-slot="code-block-copy"]')!;
    expect(button.querySelector('[data-slot="copy-idle-icon"]')).not.toBeNull();
    expect(button.querySelector('[data-slot="copy-success-icon"]')).toBeNull();
    await act(async () => {
      fireEvent.click(button);
      await Promise.resolve();
      await Promise.resolve();
    });
    expect(button.getAttribute("data-copied")).toBe("true");
    expect(button.querySelector('[data-slot="copy-success-icon"]')).not.toBeNull();
    expect(button.querySelector('[data-slot="copy-idle-icon"]')).toBeNull();
    await act(async () => {
      vi.advanceTimersByTime(1500);
    });
    expect(button.getAttribute("data-copied")).toBeNull();
    expect(button.querySelector('[data-slot="copy-idle-icon"]')).not.toBeNull();
  });

  it("Should restart the copy feedback timer when copy is clicked repeatedly", async () => {
    vi.useFakeTimers();
    const { container } = render(<CodeBlock code="compozy start" />);
    const button = container.querySelector<HTMLButtonElement>('[data-slot="code-block-copy"]')!;

    await act(async () => {
      fireEvent.click(button);
      await Promise.resolve();
      await Promise.resolve();
    });
    expect(button.getAttribute("data-copied")).toBe("true");

    await act(async () => {
      vi.advanceTimersByTime(1000);
    });

    await act(async () => {
      fireEvent.click(button);
      await Promise.resolve();
      await Promise.resolve();
    });

    await act(async () => {
      vi.advanceTimersByTime(1499);
    });
    expect(button.getAttribute("data-copied")).toBe("true");

    await act(async () => {
      vi.advanceTimersByTime(1);
    });
    expect(button.getAttribute("data-copied")).toBeNull();
  });

  it("Should keep feedback from the newest overlapping copy request", async () => {
    let releaseFirstRequest = () => {};
    const firstRequest = new Promise<void>(resolve => {
      releaseFirstRequest = resolve;
    });
    clipboard.writeText
      .mockImplementationOnce(() => firstRequest)
      .mockRejectedValueOnce(new Error("newer request blocked"));
    const { container } = render(<CodeBlock code="compozy start" />);
    const button = container.querySelector<HTMLButtonElement>('[data-slot="code-block-copy"]')!;

    fireEvent.click(button);
    fireEvent.click(button);

    await waitFor(() => {
      expect(button).toHaveAttribute("data-copy-state", "failed");
      expect(toastMocks.error).toHaveBeenCalledWith(
        "Couldn't copy to clipboard",
        expect.anything()
      );
    });

    await act(async () => {
      releaseFirstRequest();
      await Promise.resolve();
    });
    expect(button).toHaveAttribute("data-copy-state", "failed");
    expect(toastMocks.success).not.toHaveBeenCalled();
  });

  it("Should render optional line numbers and highlighted lines", () => {
    const { container } = render(
      <CodeBlock code={"one\ntwo\nthree"} showPrompt={false} showLineNumbers highlightLines={[2]} />
    );
    const lineNumbers = container.querySelectorAll('[data-slot="code-block-line-number"]');
    const highlightedLine = container.querySelector<HTMLElement>('[data-line-number="2"]');
    expect(lineNumbers).toHaveLength(3);
    expect(highlightedLine).toHaveAttribute("data-highlighted", "true");
  });

  it("Should retain highlighted prefix lines during streaming and highlight final code when streaming stops", async () => {
    const line1 = "const first: number = 1;";
    const line2 = "const second: number = 2;";
    const line3 = "export const done: boolean = true;";

    const { container, rerender } = render(
      <CodeBlock code={line1} language="typescript" streaming themeMode="dark" />
    );
    const root = container.querySelector<HTMLElement>('[data-slot="code-block"]');
    await waitFor(
      () => {
        expect(root).toHaveAttribute("data-highlight-state", "highlighted");
      },
      { timeout: 5_000 }
    );
    const firstLine = () => container.querySelector<HTMLElement>('[data-line-number="1"]');
    expect(firstLine()?.querySelectorAll('[data-slot="code-block-token"]').length).toBeGreaterThan(
      0
    );

    // Append a streamed chunk: line 1 keeps its Shiki tokens immediately while the new line stays readable.
    rerender(
      <CodeBlock code={`${line1}\n${line2}`} language="typescript" streaming themeMode="dark" />
    );
    expect(root).toHaveAttribute("data-highlight-state", "highlighted");
    expect(firstLine()?.querySelectorAll('[data-slot="code-block-token"]').length).toBeGreaterThan(
      0
    );
    expect(container.querySelector('[data-line-number="2"]')?.textContent).toContain(line2);

    // Finalize streaming with one more line: the full block highlights immediately.
    rerender(
      <CodeBlock
        code={`${line1}\n${line2}\n${line3}`}
        language="typescript"
        streaming={false}
        themeMode="dark"
      />
    );
    await waitFor(
      () => {
        const finalLine = container.querySelector<HTMLElement>('[data-line-number="3"]');
        expect(
          finalLine?.querySelectorAll('[data-slot="code-block-token"]').length
        ).toBeGreaterThan(0);
      },
      { timeout: 5_000 }
    );
    expect(root).toHaveAttribute("data-highlight-state", "highlighted");
  });

  it("Should not highlight again when streaming stops or when the block mounts again", async () => {
    const block = (streaming: boolean) => (
      <CodeBlock
        code={"const settled = true;\nexport { settled };"}
        language="typescript"
        streaming={streaming}
        themeMode="dark"
      />
    );
    const { container, rerender, unmount } = render(block(true));
    const state = (scope: HTMLElement) =>
      scope.querySelector('[data-slot="code-block"]')?.getAttribute("data-highlight-state");
    await waitFor(() => expect(state(container)).toBe("highlighted"), { timeout: 5_000 });
    const passes = vi.mocked(highlightCompozyCode).mock.calls.length;

    rerender(block(false));
    unmount();
    const returned = render(block(false));
    // The first frame has the colors: no plain text while a pass runs.
    expect(state(returned.container)).toBe("highlighted");
    expect(
      returned.container.querySelectorAll('[data-slot="code-block-token"]').length
    ).toBeGreaterThan(0);
    await act(async () => {
      await Promise.resolve();
    });
    expect(highlightCompozyCode).toHaveBeenCalledTimes(passes);
  });

  it.each([
    {
      end: "failed",
      lastPass: async () => {
        throw new Error("no tokens");
      },
    },
    {
      end: "was cut by the time limit",
      lastPass: async () => ({
        cacheRevision: null,
        language: "typescript" as const,
        lines: [{ lineNumber: 1, tokens: [{ content: "partial" }] }],
        themeName: "vitesse-dark" as const,
      }),
    },
  ])("Should run one final pass when the last pass of a stream $end", async ({ end, lastPass }) => {
    vi.spyOn(console, "error").mockImplementation(() => {});
    onTestFinished(() => {
      vi.mocked(console.error).mockRestore();
    });
    const block = (streaming: boolean) => (
      <CodeBlock
        code={`const last = "${end}";`}
        language="typescript"
        streaming={streaming}
        themeMode="dark"
      />
    );
    vi.mocked(highlightCompozyCode).mockClear();
    vi.mocked(highlightCompozyCode).mockImplementationOnce(lastPass);
    const { container, rerender } = render(block(true));
    const root = container.querySelector('[data-slot="code-block"]');
    await waitFor(() => expect(root).not.toHaveAttribute("data-highlight-state", "loading"));

    rerender(block(false));
    await waitFor(
      () =>
        expect(container.querySelectorAll('[data-slot="code-block-token"]').length).toBeGreaterThan(
          1
        ),
      { timeout: 5_000 }
    );
    expect(highlightCompozyCode).toHaveBeenCalledTimes(2);
  });

  it("Should stop after a final pass that also fails", async () => {
    const errorLog = vi.spyOn(console, "error").mockImplementation(() => {});
    onTestFinished(() => errorLog.mockRestore());
    const fail = async () => {
      throw new Error("no tokens");
    };
    const block = (streaming: boolean) => (
      <CodeBlock
        code="const never = true;"
        language="typescript"
        streaming={streaming}
        themeMode="dark"
      />
    );
    // A third pass would run the real highlighter and leave the failed state.
    vi.mocked(highlightCompozyCode).mockClear();
    vi.mocked(highlightCompozyCode).mockImplementationOnce(fail).mockImplementationOnce(fail);
    const { container, rerender } = render(block(true));
    const root = container.querySelector('[data-slot="code-block"]');
    await waitFor(() => expect(root).toHaveAttribute("data-highlight-state", "failed"));

    rerender(block(false));
    await waitFor(() => expect(highlightCompozyCode).toHaveBeenCalledTimes(2));
    await act(async () => {
      await new Promise(resolve => setTimeout(resolve, 100));
    });
    expect(highlightCompozyCode).toHaveBeenCalledTimes(2);
    expect(root).toHaveAttribute("data-highlight-state", "failed");
  });

  it("Should start one clipboard write during the click and wait for the complete value", async () => {
    let finish!: (text: string) => void;
    const deferred = new Promise<string>(resolve => {
      finish = resolve;
    });
    const read = vi.fn(() => deferred);
    class PromisedItem {
      constructor(readonly data: Record<string, Promise<Blob>>) {}
    }
    vi.stubGlobal("ClipboardItem", PromisedItem);
    onTestFinished(() => {
      vi.unstubAllGlobals();
    });
    let written: Blob | undefined;
    const write = vi.fn(async ([item]: PromisedItem[]) => {
      written = await item!.data["text/plain"];
    });
    Object.defineProperty(navigator, "clipboard", { configurable: true, value: { write } });
    const { getByRole } = render(<CopyIconButton value={read} />);
    const button = getByRole("button");
    fireEvent.click(button);
    expect(write).toHaveBeenCalledTimes(1);
    expect(button).toHaveAttribute("aria-busy", "true");
    expect(button).toHaveAttribute("data-copy-state", "pending");
    expect(button).toBeDisabled();
    fireEvent.click(button);
    expect(read).toHaveBeenCalledTimes(1);
    finish("complete");
    await waitFor(() => expect(button).toHaveAttribute("data-copy-state", "copied"));
    expect(written?.size).toBe("complete".length);
    expect(written?.type).toBe("text/plain");
    expect(button).toBeEnabled();
  });

  it("Should report an unavailable clipboard before the deferred read settles", async () => {
    Object.defineProperty(navigator, "clipboard", { configurable: true, value: undefined });
    let reject!: (error: Error) => void;
    const pending = new Promise<string>((_, fail) => {
      reject = fail;
    });
    const { getByRole } = render(<CopyIconButton value={() => pending} />);
    const button = getByRole("button");
    fireEvent.click(button);
    await waitFor(() => expect(button).toHaveAttribute("data-copy-state", "failed"));
    expect(button).toBeEnabled();
    reject(new Error("The session closed"));
  });

  it("Should report a rejected deferred value without writing partial text", async () => {
    const { getByRole } = render(
      <CopyIconButton value={() => Promise.reject(new Error("Unavailable"))} />
    );
    const button = getByRole("button");
    fireEvent.click(button);
    await waitFor(() => expect(button).toHaveAttribute("data-copy-state", "failed"));
    expect(clipboard.writeText).not.toHaveBeenCalled();
    expect(button).toBeEnabled();
  });

  it("Should export CopyIconButton as a standalone copy primitive", async () => {
    const { container } = render(<CopyIconButton value="copy me" />);
    const button = container.querySelector<HTMLButtonElement>('[data-slot="code-block-copy"]')!;
    fireEvent.click(button);
    await waitFor(() => {
      expect(clipboard.writeText).toHaveBeenCalledWith("copy me");
    });
  });

  it("Should build an on-demand value only when the reader copies it", async () => {
    const build = vi.fn(() => "large payload");
    const { container } = render(<CopyIconButton value={build} />);
    expect(build).not.toHaveBeenCalled();
    fireEvent.click(container.querySelector<HTMLButtonElement>('[data-slot="code-block-copy"]')!);
    await waitFor(() => {
      expect(clipboard.writeText).toHaveBeenCalledWith("large payload");
    });
  });
});

// Invariant: a growing block gets the same tokens as a full pass at every length, and its completed
// lines keep their identity, so a tick pays only for its new text.
describe("incremental highlighting", () => {
  const TYPESCRIPT = [
    "/* a block comment",
    "   with `ticks` and ${braces} */",
    "const sql = `select *",
    "  from ${tables.map(t => `'${t}'`).join()}",
    "  -- not a comment`;",
    "",
    "// done",
    "export type Row = { id: string };",
  ].join("\n");
  const HTML = [
    "<!-- note",
    "  still a note -->",
    "<style>",
    "  .a { color: red; /* x",
    "  */ }",
    "</style>",
    "<script>",
    "  const t = `a",
    "  ${1 + 1}`;",
    "</script>",
    "<p>end</p>",
  ].join("\r\n");

  const highlight = async (
    code: string,
    language: string,
    stream?: CodeHighlightStream,
    theme: "dark" | "light" = "dark"
  ): Promise<HighlightedCodeLine[]> => {
    const result = await highlightCompozyCode({ code, language, stream, theme });
    return result!.lines;
  };

  // One Shiki call on the whole text with its own highlighter: it shares no code with ours.
  const oracle = createHighlighterCore({
    engine: createJavaScriptRegexEngine(),
    langs: [html, typescript],
    themes: [codeThemes.dark],
    warnings: false,
  });
  const expectShikiColors = async (
    lines: readonly HighlightedCodeLine[],
    code: string,
    language: string
  ) => {
    const { tokens } = (await oracle).codeToTokens(code, {
      lang: language,
      theme: "vitesse-dark",
      tokenizeMaxLineLength: 20_000,
      tokenizeTimeLimit: 1_000,
    });
    expect(
      lines.map(line => line.tokens.map(({ color, content }) => ({ color, content }))),
      JSON.stringify(code.slice(0, 1_000))
    ).toEqual(tokens.map(line => line.map(({ color, content }) => ({ color, content }))));
  };

  it.each([
    { name: "template strings and block comments", language: "typescript", code: TYPESCRIPT },
    { name: "embedded languages and CRLF line ends", language: "html", code: HTML },
  ])("Should equal a full pass at every prefix with $name", async ({ code, language }) => {
    const stream: CodeHighlightStream = { completed: null };
    for (let end = 0; end <= code.length; end += 1) {
      const prefix = code.slice(0, end);
      const lines = await highlight(prefix, language, stream);
      expect(lines, JSON.stringify(prefix)).toEqual(await highlight(prefix, language));
      await expectShikiColors(lines, prefix, language);
    }
  });

  it("Should keep completed lines and start over on an edit, a new language or a new theme", async () => {
    const stream: CodeHighlightStream = { completed: null };
    const first = await highlight("const a = `1\n2`;\nlet", "typescript", stream);
    const grown = await highlight("const a = `1\n2`;\nlet b = 3;\n", "typescript", stream);
    expect(grown[0]).toBe(first[0]);
    expect(grown[1]).toBe(first[1]);

    const edited = "const a = 1;\n2;\nlet b = 3;\n";
    for (const [language, theme] of [
      ["typescript", "dark"],
      ["javascript", "dark"],
      ["javascript", "light"],
    ] as const) {
      expect(await highlight(edited, language, stream, theme)).toEqual(
        await highlight(edited, language, undefined, theme)
      );
    }
  });

  // Loading a language rebuilds the grammars that can embed it, which invalidates older states.
  it("Should equal a full pass after an embedded language loads in the middle of a block", async () => {
    const stream: CodeHighlightStream = { completed: null };
    const opened = "# Title\n\n```python\ndef run():\n";
    await highlight(opened, "markdown", stream);
    await highlight("x = 1", "python");

    const code = `${opened}    return """text\n    more"""\n\`\`\`\n\n**done**`;
    expect(await highlight(code, "markdown", stream)).toEqual(await highlight(code, "markdown"));
  });

  it("Should color an embedded language that loads before the first result settles", async () => {
    const code = "```go\nfunc run() {}\n```";
    const pass = vi.mocked(highlightCompozyCode).getMockImplementation()!;
    vi.mocked(highlightCompozyCode).mockImplementationOnce(async options => {
      const result = await pass(options);
      await highlight("package main", "go");
      return result;
    });
    const mount = async () => {
      const { container, unmount } = render(
        <CodeBlock code={code} language="markdown" themeMode="dark" />
      );
      const root = container.querySelector('[data-slot="code-block"]');
      await waitFor(() => expect(root).toHaveAttribute("data-highlight-state", "highlighted"), {
        timeout: 5_000,
      });
      const tokens = container.querySelectorAll(
        '[data-line-number="2"] [data-slot="code-block-token"]'
      );
      unmount();
      return Array.from(tokens, token => token.textContent);
    };
    const beforeLoad = await mount();
    const colored = (await highlight(code, "markdown"))[1]!.tokens.map(token => token.content);

    expect(beforeLoad).not.toEqual(colored);
    expect(await mount()).toEqual(colored);
  });

  it("Should color an embedded language that loads between the last pass and the end of a stream", async () => {
    const code = "```sql\nselect 1;\n```";
    const block = (streaming: boolean) => (
      <CodeBlock code={code} language="markdown" streaming={streaming} themeMode="dark" />
    );
    const { container, rerender } = render(block(true));
    const contents = () =>
      Array.from(
        container.querySelectorAll('[data-line-number="2"] [data-slot="code-block-token"]'),
        token => token.textContent
      );
    await waitFor(() => expect(contents()).not.toEqual([]), { timeout: 5_000 });
    await highlight("select 1;", "sql");
    const colored = (await highlight(code, "markdown"))[1]!.tokens.map(token => token.content);
    expect(contents()).not.toEqual(colored);

    rerender(block(false));
    await waitFor(() => expect(contents()).toEqual(colored), { timeout: 5_000 });
  });

  it("Should not keep a pass that the time limit may have cut", async () => {
    const stream: CodeHighlightStream = { completed: null };
    const code = "const a = `1\n2`;\n";
    let now = 0;
    const clock = vi.spyOn(Date, "now").mockImplementation(() => (now += 2_000));
    const cut = await highlightCompozyCode({ code, language: "typescript", stream, theme: "dark" });
    clock.mockRestore();
    expect(cut?.cacheRevision).toBeNull();

    const grown = `${code}let b = 3;`;
    expect(await highlight(grown, "typescript", stream)).toEqual(
      await highlight(grown, "typescript")
    );
  });

  it("Should equal a full pass after a line that is too long to highlight", async () => {
    const stream: CodeHighlightStream = { completed: null };
    const opened = "const a = `\n";
    const long = `${opened}${"x".repeat(20_000)}\n`;
    for (const code of [opened, long, `${long}end`, `${long}end\`;\nconst b = 1;\n`]) {
      await expectShikiColors(await highlight(code, "typescript", stream), code, "typescript");
    }
  });

  it("Should bound the settled results by entries and by bytes, oldest first", () => {
    const key = (code: string) => ({ code, language: "typescript", theme: "dark" as const });
    const lines = (content: string): HighlightedCodeLine[] => [
      { lineNumber: 1, tokens: [{ content }] },
    ];
    const byEntries = createCodeHighlightCache({ maxBytes: 1_000_000, maxEntries: 2 });
    byEntries.write(key("a"), lines("a"));
    byEntries.write(key("b"), lines("b"));
    byEntries.write(key("a"), lines("a"));
    byEntries.write(key("c"), lines("c"));
    expect(byEntries.read(key("a"))).toEqual(lines("a"));
    expect(byEntries.read(key("b"))).toBeUndefined();
    expect(byEntries.read(key("c"))).toEqual(lines("c"));

    const byBytes = createCodeHighlightCache({ maxBytes: 10_000, maxEntries: 100 });
    const [large, other, oversized] = ["l", "o", "x"].map(char => char.repeat(2_000));
    byBytes.write(key(large!), lines(large!));
    byBytes.write(key(other!), lines(other!));
    expect(byBytes.read(key(large!))).toBeUndefined();
    expect(byBytes.read(key(other!))).toBeDefined();
    byBytes.write(key(oversized!.repeat(2)), lines(oversized!.repeat(2)));
    expect(byBytes.read(key(oversized!.repeat(2)))).toBeUndefined();
    expect(byBytes.read(key(other!))).toBeDefined();
  });
});
