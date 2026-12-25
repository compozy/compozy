import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { MonoId } from "../mono-id";

describe("MonoId", () => {
  it("Should retain the case of a branch name by default", () => {
    const { container } = render(<MonoId value="Fix/Issue-ABC123" />);
    const root = container.querySelector<HTMLElement>('[data-slot="mono-id"]');
    expect(root?.dataset.size).toBe("default");

    const value = container.querySelector<HTMLElement>('[data-slot="mono-id-value"]');
    expect(value?.textContent).toBe("Fix/Issue-ABC123");
  });

  it("Should render an inline copy button only when copy is true", () => {
    const { rerender } = render(<MonoId value="run_abc" />);
    expect(screen.queryByRole("button", { name: /copy/i })).toBeNull();

    rerender(<MonoId value="run_abc" copy />);
    expect(screen.getByRole("button", { name: /copy/i })).toBeInTheDocument();
  });

  it("Should copy the exact webhook identifier by default", async () => {
    const writeText = vi.fn().mockResolvedValue(undefined);
    Object.assign(navigator, { clipboard: { writeText } });
    render(<MonoId value="wh_AbC" copy />);
    fireEvent.click(screen.getByRole("button", { name: /copy/i }));
    expect(writeText).toHaveBeenCalledWith("wh_AbC");
    // Settle the async copied-state update inside act (aria-label flips to copiedLabel).
    await screen.findByRole("button", { name: /copied/i });
  });

  it("Should still use lowercase when the caller explicitly requests it", async () => {
    const writeText = vi.fn().mockResolvedValue(undefined);
    Object.assign(navigator, { clipboard: { writeText } });
    render(<MonoId value="RUN_ABC" preserveCase={false} copy />);
    expect(screen.getByText("run_abc")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: /copy/i }));
    expect(writeText).toHaveBeenCalledWith("run_abc");
    await screen.findByRole("button", { name: /copied/i });
  });

  it("Should preserve casing in the rendered value when preserveCase is set", () => {
    const ref = "vault:mcp/ws/ws-platform/github-local/env/QA_TYPED_TOKEN";
    const { container } = render(<MonoId value={ref} preserveCase />);
    const value = container.querySelector<HTMLElement>('[data-slot="mono-id-value"]');
    expect(value?.textContent).toBe(ref);
  });

  it("Should copy the case-preserved value when preserveCase and copy are set", async () => {
    const ref = "vault:mcp/ws/ws-platform/github-local/env/QA_TYPED_TOKEN";
    const writeText = vi.fn().mockResolvedValue(undefined);
    Object.assign(navigator, { clipboard: { writeText } });
    render(<MonoId value={ref} preserveCase copy />);
    fireEvent.click(screen.getByRole("button", { name: /copy/i }));
    expect(writeText).toHaveBeenCalledWith(ref);
    // Settle the async copied-state update inside act (aria-label flips to copiedLabel).
    await screen.findByRole("button", { name: /copied/i });
  });

  // Invariant: the button never says that a copy worked when the clipboard has nothing of it.
  it.each([
    ["the clipboard refuses", { writeText: vi.fn().mockRejectedValue(new Error("denied")) }],
    ["the page has no clipboard", undefined],
  ])("Should say that the copy failed when %s", async (_case, clipboard) => {
    Object.assign(navigator, { clipboard });
    render(<MonoId value="run_abc" copy />);
    fireEvent.click(screen.getByRole("button", { name: "Copy identifier" }));
    const failed = await screen.findByRole("button", { name: "Copy failed" });
    expect(failed).toHaveAttribute("data-copy-state", "failed");
    expect(screen.queryByRole("button", { name: "Copied" })).toBeNull();
  });
});
