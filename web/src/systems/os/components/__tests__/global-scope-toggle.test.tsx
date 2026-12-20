// Suite: menubar All projects globe
// Invariant: the one scope control — a locked globe toggle never fires a change, the flip
// announces through the polite live region only on state change (never on mount), and the
// locked reason composes into the accessible name. Pressed state is aria-pressed.
// Boundary IN: the presentational toggle. Boundary OUT: store wiring (desktop shell suites).

import { getLocalePreference, setLocalePreference } from "@compozy/i18n";
import { act, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";

import { UIProvider } from "@compozy/ui";

import { GlobalScopeToggle } from "../global-scope-toggle";

function renderToggle(props: Partial<React.ComponentProps<typeof GlobalScopeToggle>> = {}) {
  const onCheckedChange = vi.fn();
  const view = render(
    <UIProvider reducedMotion="never" skipAnimations>
      <GlobalScopeToggle
        checked={false}
        tooltip="All projects"
        onCheckedChange={onCheckedChange}
        {...props}
      />
    </UIProvider>
  );
  return { ...view, onCheckedChange };
}

function rerenderToggle(
  view: ReturnType<typeof renderToggle>,
  props: Partial<React.ComponentProps<typeof GlobalScopeToggle>>
) {
  view.rerender(
    <UIProvider reducedMotion="never" skipAnimations>
      <GlobalScopeToggle
        checked={false}
        tooltip="All projects"
        onCheckedChange={view.onCheckedChange}
        {...props}
      />
    </UIProvider>
  );
}

describe("GlobalScopeToggle", () => {
  it("Should flip through click and report the next state", async () => {
    const user = userEvent.setup();
    const { onCheckedChange } = renderToggle();

    const control = screen.getByRole("button", { name: "All projects" });
    expect(control).toHaveAttribute("aria-pressed", "false");
    await user.click(control);

    expect(onCheckedChange).toHaveBeenCalledWith(true);
  });

  it("Should stay inert while locked and expose the reason in its name", async () => {
    const user = userEvent.setup();
    const { onCheckedChange } = renderToggle({
      checked: true,
      locked: true,
      lockedReason: "Add a workspace to scope down",
    });

    const control = screen.getByRole("button", {
      name: "All projects — Add a workspace to scope down",
    });
    expect(control).toHaveAttribute("aria-pressed", "true");
    expect(control).toHaveAttribute("aria-disabled", "true");

    await user.click(control);
    expect(onCheckedChange).not.toHaveBeenCalled();
  });

  it("updates the mounted toggle and its announcement when the language changes", () => {
    const previous = getLocalePreference();
    try {
      setLocalePreference("en");
      const view = renderToggle();
      const control = screen.getByRole("button", { name: "All projects" });
      rerenderToggle(view, { checked: true });
      act(() => setLocalePreference("pt-BR"));
      expect(control).toHaveAccessibleName("Todos os projetos");
      expect(control).toHaveAttribute("aria-pressed", "true");
      expect(view.container.querySelector('[aria-live="polite"]')).toHaveTextContent(
        "Todos os projetos ativados"
      );
      expect(view.onCheckedChange).not.toHaveBeenCalled();
    } finally {
      act(() => setLocalePreference(previous));
    }
  });

  it("Should announce flips through the live region but never on mount", () => {
    const view = renderToggle({ checked: false });
    const liveRegion = () => document.querySelector('[aria-live="polite"]');

    expect(liveRegion()).toHaveTextContent("");

    rerenderToggle(view, { checked: true });
    expect(liveRegion()).toHaveTextContent("All projects on");

    rerenderToggle(view, { checked: false });
    expect(liveRegion()).toHaveTextContent("All projects off");
  });
});
