// Invariant: the compact times match the web app (`formatCompactRelativeTime` and
// `formatWorkingElapsed`), with the plural of each language. Owning layer: the pure time formatters
// of the phone.
import { pluralForm } from "../plural";
import { formatElapsed, formatRelativeTime, formatShortTime } from "../time";

const NOW = new Date("2026-12-21T12:00:00Z");
const MINUTE = 60_000;
const HOUR = 60 * MINUTE;
const DAY = 24 * HOUR;
const before = (age: number) => new Date(NOW.getTime() - age);

describe("formatShortTime", () => {
  it.each([
    [59_000, "now", "agora"],
    [-5_000, "now", "agora"],
    [MINUTE, "1m", "1 min"],
    [2 * HOUR, "2h", "2 h"],
    [3 * DAY, "3d", "3 d"],
    [15 * DAY, "2w", "2 sem"],
    [40 * DAY, "1mo", "1 mês"],
    [130 * DAY, "4mo", "4 meses"],
    [400 * DAY, "1y", "1 ano"],
    [800 * DAY, "2y", "2 anos"],
  ])("Should show an age of %d ms as %s and %s", (age, english, portuguese) => {
    expect(formatShortTime(before(age), NOW, "en")).toBe(english);
    expect(formatShortTime(before(age), NOW, "pt-BR")).toBe(portuguese);
  });
});

describe("formatRelativeTime", () => {
  it("Should show a date in the order of the language after a week", () => {
    expect(formatRelativeTime(before(DAY), NOW, "pt-BR")).toBe("ontem");
    expect(formatRelativeTime(before(10 * DAY), NOW, "en")).toBe("Dec 11");
    expect(formatRelativeTime(before(10 * DAY), NOW, "pt-BR")).toMatch(/^11 de dez\.?$/);
  });

  it("Should show the year of a date that is not in this year", () => {
    expect(formatRelativeTime(before(370 * DAY), NOW, "en")).toBe("Dec 16, 2025");
    expect(formatRelativeTime(before(370 * DAY), NOW, "pt-BR")).toMatch(/^16 de dez\.? de 2025$/);
  });
});

describe("formatElapsed", () => {
  it.each([
    [-1, "0s", "0s"],
    [42_900, "42s", "42s"],
    [2 * MINUTE, "2m", "2min"],
    [6 * MINUTE + 12_000, "6m 12s", "6min 12s"],
    [HOUR, "1h", "1h"],
    [HOUR + 4 * MINUTE, "1h 4m", "1h 4min"],
  ])("Should show %d ms of work as %s and %s", (ms, english, portuguese) => {
    expect(formatElapsed(ms, "en")).toBe(english);
    expect(formatElapsed(ms, "pt-BR")).toBe(portuguese);
  });
});

describe("pluralForm", () => {
  it.each(["en", "pt-BR"] as const)("Should agree with Intl.PluralRules in %s", locale => {
    const rules = new Intl.PluralRules(locale);
    for (const count of [0, 1, 1.5, 2, 21]) {
      expect(pluralForm(count, locale)).toBe(rules.select(count));
    }
  });
});
