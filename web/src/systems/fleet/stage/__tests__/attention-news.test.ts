import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { AttentionNews, QUIET_MS, type Ask, type News } from "../attention-news";

const ask = (key: string): Ask => ({ key, title: `Session ${key}`, computer: "studio" });

describe("AttentionNews", () => {
  beforeEach(() => {
    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout", "performance"] });
  });
  afterEach(() => {
    vi.useRealTimers();
  });

  function heard(): { source: AttentionNews; told: News[] } {
    const source = new AttentionNews();
    const told: News[] = [];
    source.listen(news => told.push(news));
    return { source, told };
  }

  it("Should tell only the questions that arrive after the first picture", () => {
    const { source, told } = heard();
    source.update([ask("a")]);
    expect(told).toEqual([]);

    source.update([ask("a"), ask("b")]);
    source.update([ask("a"), ask("b")]);
    expect(told).toEqual([{ id: 1, ask: ask("b"), count: 1 }]);
  });

  it("Should tell a burst as one message after ten quiet seconds", () => {
    const { source, told } = heard();
    source.update([]);
    source.update([ask("a")]);
    source.update([ask("a"), ask("b")]);
    source.update([ask("a"), ask("b"), ask("c")]);
    vi.advanceTimersByTime(QUIET_MS - 1);
    expect(told).toHaveLength(1);

    vi.advanceTimersByTime(1);
    expect(told).toHaveLength(2);
    expect(told[1]).toEqual({ id: 2, ask: ask("b"), count: 2 });
  });

  it("Should not tell a question that got its answer during the wait", () => {
    const { source, told } = heard();
    source.update([]);
    source.update([ask("a")]);
    source.update([ask("a"), ask("b")]);
    source.update([ask("a")]);
    vi.advanceTimersByTime(QUIET_MS * 2);
    expect(told).toHaveLength(1);
  });
});
