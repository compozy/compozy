// Invariant: the toggle names and shows the theme it switches TO, and hands the press to its owner.
import { getLocalePreference, setLocalePreference } from "@compozy/i18n";
import { act, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";

import { ThemeToggle } from "../theme-toggle";

describe("ThemeToggle", () => {
  it("Should update the accessible name without changing the current theme or focus", () => {
    const original = getLocalePreference();
    const onClick = vi.fn();
    try {
      setLocalePreference("en");
      render(<ThemeToggle resolvedTheme="dark" onClick={onClick} />);
      const button = screen.getByRole("button", { name: "Switch to light mode" });
      button.focus();
      act(() => {
        setLocalePreference("pt-BR");
      });
      expect(screen.getByRole("button", { name: "Mudar para o modo claro" })).toBe(button);
      expect(button).toHaveFocus();
      expect(button).toHaveAttribute("data-resolved-theme", "dark");
      expect(onClick).not.toHaveBeenCalled();
    } finally {
      act(() => {
        setLocalePreference(original);
      });
    }
  });
  it("Should offer light mode with a sun while dark is painted", () => {
    render(<ThemeToggle resolvedTheme="dark" />);
    const button = screen.getByRole("button", { name: "Switch to light mode" });
    expect(button).toHaveAttribute("type", "button");
    expect(button.querySelector('[data-slot="theme-toggle-sun"]')).not.toBeNull();
  });

  it("Should offer dark mode with a moon while light is painted", () => {
    render(<ThemeToggle resolvedTheme="light" />);
    const button = screen.getByRole("button", { name: "Switch to dark mode" });
    expect(button.querySelector('[data-slot="theme-toggle-moon"]')).not.toBeNull();
  });

  it("Should hand each press to the owner", async () => {
    const onClick = vi.fn();
    render(<ThemeToggle onClick={onClick} resolvedTheme="dark" />);
    await userEvent.click(screen.getByRole("button", { name: "Switch to light mode" }));
    expect(onClick).toHaveBeenCalledTimes(1);
  });
});
