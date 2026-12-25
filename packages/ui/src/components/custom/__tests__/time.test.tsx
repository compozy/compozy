import { getLocalePreference, setLocalePreference } from "@compozy/i18n";
import { act, render } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { formatRelativeTime } from "../../../lib/format-time";
import { useRelativeTick } from "../hooks/use-relative-tick";
import { Time } from "../time";

const FIXED_NOW = new Date("2026-05-11T12:00:00Z").getTime();

function StartedSentence({ iso }: { iso: string }) {
  return <p>Started {formatRelativeTime(iso, useRelativeTick(iso), "en")}</p>;
}

describe("Time", () => {
  beforeEach(() => {
    vi.useFakeTimers();
    vi.setSystemTime(FIXED_NOW);
  });

  afterEach(() => {
    vi.useRealTimers();
  });

  it("Should translate relative text and absolute titles without replacing the instant", () => {
    const original = getLocalePreference();
    try {
      setLocalePreference("en");
      const iso = new Date(FIXED_NOW - 300_000).toISOString();
      const { container } = render(<Time iso={iso} />);
      const node = container.querySelector("time");
      const title = node?.title;
      expect(node?.textContent).toBe("5m ago");
      act(() => {
        setLocalePreference("pt-BR");
      });
      expect(container.querySelector("time")).toBe(node);
      expect(node?.dateTime).toBe(iso);
      expect(node?.textContent).toBe("há 5min");
      expect(node?.title).not.toBe(title);
      act(() => {
        setLocalePreference("en");
      });
      expect(node?.title).toBe(title);
    } finally {
      act(() => {
        setLocalePreference(original);
      });
    }
  });

  it("Should render <time dateTime> with relative text by default", () => {
    const past = new Date(FIXED_NOW - 5 * 60_000).toISOString();
    const { container } = render(<Time iso={past} />);
    const node = container.querySelector<HTMLTimeElement>('[data-slot="time"]');
    expect(node?.getAttribute("datetime")).toBe(past);
    expect(node?.dataset.mode).toBe("relative");
    expect(node?.textContent).toBe("5m ago");
    expect(node?.getAttribute("title")).toMatch(/2026/);
  });

  it("Should render the absolute timestamp when mode is absolute", () => {
    const past = new Date(FIXED_NOW - 5 * 60_000).toISOString();
    const { container } = render(<Time iso={past} mode="absolute" />);
    const node = container.querySelector<HTMLTimeElement>('[data-slot="time"]');
    expect(node?.dataset.mode).toBe("absolute");
    expect(node?.textContent).toMatch(/2026/);
    expect(node?.getAttribute("title")).toBe("5m ago");
  });

  it("Should keep the absolute mode's relative tooltip current when iso changes later", () => {
    const past = new Date(FIXED_NOW - 5 * 60_000).toISOString();
    const { container, rerender } = render(<Time iso={past} mode="absolute" />);
    const node = container.querySelector<HTMLTimeElement>('[data-slot="time"]');

    act(() => {
      vi.advanceTimersByTime(10 * 60_000);
    });
    expect(node?.getAttribute("title")).toBe("15m ago");

    rerender(<Time iso={new Date(Date.now()).toISOString()} mode="absolute" />);
    expect(node?.getAttribute("title")).toBe("just now");
  });

  it("Should move the date on hover to a new time zone in an open window", () => {
    const zone = process.env.TZ;
    process.env.TZ = "America/New_York";
    try {
      const { container } = render(<Time iso="2026-05-11T11:55:00Z" />);
      const node = container.querySelector<HTMLTimeElement>('[data-slot="time"]');
      expect(node?.title).toContain("07:55");

      process.env.TZ = "Asia/Tokyo";
      act(() => {
        vi.advanceTimersByTime(30_000);
      });
      expect(node?.title).toContain("20:55");
    } finally {
      if (zone === undefined) delete process.env.TZ;
      else process.env.TZ = zone;
    }
  });

  it("Should measure an iso that arrives between ticks against the current clock", () => {
    const past = new Date(FIXED_NOW - 5 * 60_000).toISOString();
    const { container, rerender } = render(
      <Time iso={past} mode="compact" refreshMs={60 * 60_000} />
    );
    const node = container.querySelector<HTMLTimeElement>('[data-slot="time"]');

    act(() => {
      vi.advanceTimersByTime(10 * 60_000);
    });
    rerender(
      <Time
        iso={new Date(Date.now() - 2 * 60_000).toISOString()}
        mode="compact"
        refreshMs={60 * 60_000}
      />
    );
    expect(node?.textContent).toBe("2m");
  });

  it("Should render the compact relative text with the absolute timestamp as its title", () => {
    const past = new Date(FIXED_NOW - 5 * 60_000).toISOString();
    const { container } = render(<Time iso={past} mode="compact" />);
    const node = container.querySelector<HTMLTimeElement>('[data-slot="time"]');
    expect(node?.dataset.mode).toBe("compact");
    expect(node?.textContent).toBe("5m");
    expect(node?.getAttribute("title")).toMatch(/2026/);

    act(() => {
      vi.advanceTimersByTime(60_000);
    });
    expect(node?.textContent).toBe("6m");
  });

  it("Should refresh the rendered relative string after the 30s tick", () => {
    const start = new Date(FIXED_NOW - 5_000).toISOString();
    const { container } = render(<Time iso={start} />);
    const node = container.querySelector<HTMLTimeElement>('[data-slot="time"]');
    expect(node?.textContent).toBe("just now");

    act(() => {
      vi.advanceTimersByTime(60_000);
    });
    expect(node?.textContent).not.toBe("just now");
    expect(node?.textContent).toBe("1m ago");
  });

  it("Should advance a relative time inside a sentence through useRelativeTick", () => {
    const start = new Date(FIXED_NOW - 5 * 60_000).toISOString();
    const { container } = render(<StartedSentence iso={start} />);
    expect(container.textContent).toBe("Started 5m ago");

    act(() => {
      vi.advanceTimersByTime(60_000);
    });
    expect(container.textContent).toBe("Started 6m ago");
  });

  it("Should render the — fallback for invalid ISO input", () => {
    const { container } = render(<Time iso="not-an-iso" />);
    const node = container.querySelector<HTMLTimeElement>('[data-slot="time"]');
    expect(node?.textContent).toBe("—");
  });
});
