import { act, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import * as React from "react";
import { describe, expect, it, vi } from "vitest";

import { MarkdownEditor, type MarkdownEditorProps } from "../markdown-editor";

function Harness(props: Partial<MarkdownEditorProps> & { initial?: string }) {
  const [value, setValue] = React.useState(props.initial ?? "");
  return (
    <MarkdownEditor
      aria-label="Note"
      {...props}
      onValueChange={next => {
        setValue(next);
        props.onValueChange?.(next);
      }}
      value={value}
    />
  );
}

describe("MarkdownEditor", () => {
  it("Should render Markdown as formatted text", async () => {
    render(<Harness initial={"Waiting on **review**\n\n- one\n- two"} />);
    const box = await screen.findByRole("textbox", { name: "Note" });
    expect(box.querySelector("strong")).toHaveTextContent("review");
    expect(box.querySelectorAll("li")).toHaveLength(2);
  });

  it.each([false, true])(
    "Should focus on mount and respect focus changes before the next frame with StrictMode %s",
    reactStrictMode => {
      vi.useFakeTimers();
      const { unmount } = render(
        <>
          <Harness autoFocus initial="draft" />
          <input aria-label="Next field" />
        </>,
        { reactStrictMode }
      );
      try {
        expect(screen.getByRole("textbox", { name: "Note" })).toHaveFocus();
        const field = screen.getByRole("textbox", { name: "Next field" });
        act(() => field.focus());
        act(() => {
          vi.advanceTimersToNextFrame();
        });
        expect(field).toHaveFocus();
      } finally {
        unmount();
        vi.runOnlyPendingTimers();
        vi.useRealTimers();
      }
    }
  );

  it("Should leave focus on another field selected before StrictMode replays the mount", () => {
    let transferred = false;
    render(
      <>
        <Harness autoFocus initial="draft" />
        <input
          aria-label="Next field"
          ref={field => {
            if (!field || transferred) return;
            transferred = true;
            field.focus();
          }}
        />
      </>,
      { reactStrictMode: true }
    );
    expect(screen.getByRole("textbox", { name: "Next field" })).toHaveFocus();
  });

  it("Should write a toolbar mark back as Markdown", async () => {
    const user = userEvent.setup();
    const onValueChange = vi.fn();
    render(<Harness initial="ship it" onValueChange={onValueChange} />);
    const box = await screen.findByRole("textbox", { name: "Note" });
    await user.click(box);
    await user.keyboard("{Control>}a{/Control}");
    await user.click(screen.getByRole("button", { name: "Bold" }));
    await waitFor(() => expect(onValueChange).toHaveBeenLastCalledWith("**ship it**"));
    expect(screen.getByRole("button", { name: "Bold" })).toHaveAttribute("aria-pressed", "true");
    await user.click(screen.getByRole("button", { name: "Bulleted list" }));
    await waitFor(() => expect(onValueChange).toHaveBeenLastCalledWith("- **ship it**"));
  });

  it("Should allow keyboard access to a long disabled field without editing or submitting it", async () => {
    const user = userEvent.setup();
    const onSubmit = vi.fn();
    const onValueChange = vi.fn();
    render(
      <Harness
        disabled
        initial={"Long note\n\n".repeat(40) + "End"}
        onSubmit={onSubmit}
        onValueChange={onValueChange}
      />
    );
    const box = await screen.findByRole("textbox", { name: "Note" });
    expect(box).toHaveAttribute("contenteditable", "false");
    expect(box).toHaveAttribute("aria-readonly", "true");
    expect(box).toHaveTextContent("End");
    await user.tab();
    expect(box).toHaveFocus();
    await user.keyboard("{Control>}{Enter}{/Control}");
    expect(onSubmit).not.toHaveBeenCalled();
    expect(onValueChange).not.toHaveBeenCalled();
  });

  it("Should submit on Mod+Enter", async () => {
    const user = userEvent.setup();
    const onSubmit = vi.fn();
    render(<Harness initial="note" onSubmit={onSubmit} />);
    await user.click(await screen.findByRole("textbox", { name: "Note" }));
    // jsdom reports a non-Apple platform, so Mod is Control.
    await user.keyboard("{Control>}{Enter}{/Control}");
    expect(onSubmit).toHaveBeenCalledTimes(1);
  });

  it("Should keep the current link when the typed address is refused", async () => {
    const user = userEvent.setup();
    const onValueChange = vi.fn();
    render(<Harness initial="[spec](https://compozy.com)" onValueChange={onValueChange} />);
    const box = await screen.findByRole("textbox", { name: "Note" });
    await user.click(box);
    await user.keyboard("{Control>}a{/Control}");
    await user.click(screen.getByRole("button", { name: "Link" }));
    const address = await screen.findByRole("textbox", { name: "Link address" });
    await user.clear(address);
    await user.type(address, "ftp://example.com");
    expect(address).toHaveAttribute("aria-invalid", "true");
    expect(screen.getByRole("button", { name: "Apply" })).toBeDisabled();
    // A scheme with no host is refused the same way.
    await user.clear(address);
    await user.type(address, "https://");
    expect(address).toHaveAttribute("aria-invalid", "true");
    await user.keyboard("{Enter}");
    expect(onValueChange).not.toHaveBeenCalled();
    expect(box.querySelector("a")).toHaveAttribute("href", "https://compozy.com");
  });

  it("Should take an outside reset of the value", async () => {
    function Resettable() {
      const [value, setValue] = React.useState("draft");
      return (
        <>
          <MarkdownEditor aria-label="Note" onValueChange={setValue} value={value} />
          <button onClick={() => setValue("")} type="button">
            Reset
          </button>
        </>
      );
    }
    const user = userEvent.setup();
    render(<Resettable />);
    const box = await screen.findByRole("textbox", { name: "Note" });
    expect(box).toHaveTextContent("draft");
    await user.click(screen.getByRole("button", { name: "Reset" }));
    expect(box).toHaveTextContent("");
  });

  it("Should drop the short field's scroll bound in the tall height", async () => {
    render(<Harness height="tall" initial="a page of instructions" />);
    const box = await screen.findByRole("textbox", { name: "Note" });
    const scroller = box.closest("[data-height]");
    expect(scroller).toHaveAttribute("data-height", "tall");
    expect(scroller).not.toHaveClass("max-h-60");
  });
});
