import { getLocalePreference, setLocalePreference } from "@compozy/i18n";
import { act, render } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { splitTickerText } from "../hooks/use-number-ticker";
import { NumberTicker } from "../number-ticker";

describe("splitTickerText", () => {
  it("Should key digits from the right so columns keep identity across magnitudes", () => {
    expect(splitTickerText("1,234")).toEqual([
      { key: "d3", kind: "digit", digit: 1 },
      { key: "s0", kind: "char", char: "," },
      { key: "d2", kind: "digit", digit: 2 },
      { key: "d1", kind: "digit", digit: 3 },
      { key: "d0", kind: "digit", digit: 4 },
    ]);
    expect(splitTickerText("$9")).toEqual([
      { key: "s0", kind: "char", char: "$" },
      { key: "d0", kind: "digit", digit: 9 },
    ]);
  });
});

describe("NumberTicker", () => {
  it("Should change decimal and group separators on the existing ticker", () => {
    const original = getLocalePreference();
    try {
      setLocalePreference("en");
      const { container } = render(<NumberTicker value={12345.6} />);
      const label = container.querySelector(".sr-only");
      expect(label).toHaveTextContent("12,345.6");
      act(() => {
        setLocalePreference("pt-BR");
      });
      expect(label).toHaveTextContent("12.345,6");
    } finally {
      act(() => {
        setLocalePreference(original);
      });
    }
  });
  it("Should expose the formatted value as text and hide the digit stacks", () => {
    const { container } = render(<NumberTicker value={12345} />);
    const ticker = container.querySelector('[data-slot="number-ticker"]');

    expect(ticker).toHaveTextContent("12,345");
    expect(ticker?.querySelector(".sr-only")).toHaveTextContent("12,345");
    expect(ticker?.querySelector('[aria-hidden="true"]')).not.toBeNull();
  });

  it("Should use a custom formatter and keep the readable text current", () => {
    const format = (value: number) => `$${value.toFixed(2)}`;
    const { container, rerender } = render(<NumberTicker format={format} value={3.5} />);
    const readable = () => container.querySelector('[data-slot="number-ticker"] .sr-only');

    expect(readable()).toHaveTextContent("$3.50");
    rerender(<NumberTicker format={format} value={12} />);
    expect(readable()).toHaveTextContent("$12.00");
  });

  it("Should show a placeholder for a value that is not finite", () => {
    const { container } = render(<NumberTicker value={Number.NaN} />);

    expect(container.querySelector(".sr-only")).toHaveTextContent("-");
  });
});
