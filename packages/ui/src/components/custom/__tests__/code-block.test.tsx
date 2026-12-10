import { act, fireEvent, render, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { CodeBlock, CopyIconButton } from "../code-block";

const toastMocks = vi.hoisted(() => ({
  error: vi.fn(),
  success: vi.fn(),
}));

vi.mock("sonner", () => ({ toast: toastMocks }));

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
      expect(toastMocks.error).toHaveBeenCalledWith("Couldn't copy to clipboard");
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
      expect(toastMocks.error).toHaveBeenCalledWith("Couldn't copy to clipboard");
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
      expect(toastMocks.error).toHaveBeenCalledWith("Couldn't copy to clipboard");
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

  it("Should export CopyIconButton as a standalone copy primitive", async () => {
    const { container } = render(<CopyIconButton value="copy me" />);
    const button = container.querySelector<HTMLButtonElement>('[data-slot="code-block-copy"]')!;
    fireEvent.click(button);
    await waitFor(() => {
      expect(clipboard.writeText).toHaveBeenCalledWith("copy me");
    });
  });
});
