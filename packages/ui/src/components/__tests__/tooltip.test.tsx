import { useState } from "react";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";

import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from "../tooltip";
import { Button } from "../button";

function TooltipExample({ delay = 0 }: { delay?: number }) {
  return (
    <TooltipProvider delay={delay}>
      <Tooltip>
        <TooltipTrigger render={<Button>Target</Button>} />
        <TooltipContent>Keyboard shortcut: ⌘K</TooltipContent>
      </Tooltip>
    </TooltipProvider>
  );
}

function AnchoredTooltipExample() {
  const [anchor, setAnchor] = useState<HTMLElement | null>(null);
  return (
    <TooltipProvider delay={0}>
      <Button onFocus={event => setAnchor(event.currentTarget)} onBlur={() => setAnchor(null)}>
        Session badge
      </Button>
      {anchor !== null ? (
        <Tooltip
          open
          onOpenChange={next => {
            if (!next) setAnchor(null);
          }}
        >
          <TooltipContent anchor={anchor}>2 child sessions</TooltipContent>
        </Tooltip>
      ) : null}
    </TooltipProvider>
  );
}

describe("Tooltip", () => {
  it("Should close when the trigger is blurred", async () => {
    const user = userEvent.setup();
    render(<TooltipExample delay={0} />);
    expect(screen.queryByText(/Keyboard shortcut/)).not.toBeInTheDocument();
    await user.tab();
    await waitFor(() => expect(screen.getByText(/Keyboard shortcut/)).toBeInTheDocument());
    await user.tab();
    await waitFor(() => expect(screen.queryByText(/Keyboard shortcut/)).not.toBeInTheDocument(), {
      timeout: 1500,
    });
  });

  it("Should throw when TooltipContent is used outside <Tooltip>", () => {
    const originalError = console.error;
    console.error = () => {};
    expect(() =>
      render(
        <TooltipProvider>
          <TooltipContent>orphan</TooltipContent>
        </TooltipProvider>
      )
    ).toThrow(/Tooltip\.\* components must be used inside <Tooltip>/);
    console.error = originalError;
  });

  it("Should respect a controlled open prop", async () => {
    const { rerender } = render(
      <TooltipProvider>
        <Tooltip open={false}>
          <TooltipTrigger render={<Button>Trigger</Button>} />
          <TooltipContent>controlled body</TooltipContent>
        </Tooltip>
      </TooltipProvider>
    );
    expect(screen.queryByText("controlled body")).not.toBeInTheDocument();
    rerender(
      <TooltipProvider>
        <Tooltip open={true}>
          <TooltipTrigger render={<Button>Trigger</Button>} />
          <TooltipContent>controlled body</TooltipContent>
        </Tooltip>
      </TooltipProvider>
    );
    await waitFor(() => expect(screen.getByText("controlled body")).toBeInTheDocument());
  });

  it("Should position a controlled tooltip at an explicit anchor without TooltipTrigger", async () => {
    const user = userEvent.setup();
    render(<AnchoredTooltipExample />);
    expect(screen.queryByText("2 child sessions")).not.toBeInTheDocument();

    const target = screen.getByRole("button", { name: "Session badge" });
    const rectSpy = vi
      .spyOn(target, "getBoundingClientRect")
      .mockReturnValue(DOMRect.fromRect({ x: 120, y: 80, width: 0, height: 0 }));
    try {
      await user.tab();
      const content = await screen.findByText("2 child sessions");
      const popup = content.closest<HTMLElement>('[data-slot="tooltip-content"]')!;
      const positioner = popup.parentElement!;

      // Default side="top" with sideOffset=4 places the popup above the explicit anchor: y=80 - 4.
      await waitFor(() => {
        expect(rectSpy).toHaveBeenCalled();
        expect(popup).toHaveAttribute("data-side", "top");
        expect(positioner.style.transform).toBe("translate(120px, 76px)");
      });

      await user.tab();
      await waitFor(() => expect(screen.queryByText("2 child sessions")).not.toBeInTheDocument(), {
        timeout: 1500,
      });
    } finally {
      rectSpy.mockRestore();
    }
  });
});
