// Suite: palette domain filter projection
// Invariant: a chip names the status that its rows show, synonyms collapse onto one chip, unknown statuses keep their slug, and empty filters stay labeled.
// Boundary IN: domainChips / domainFilter / domainEmptyMessage.
// Boundary OUT: OsPaletteDomainChips rendering.
import { describe, expect, it } from "vitest";

import { domainChips, domainEmptyMessage, domainFilter } from "../os-palette-domain-filters";
import type { OsPaletteDomainRow } from "../use-os-palette-domain-search";

function row(status?: string): OsPaletteDomainRow {
  return {
    key: `loop:${status ?? "none"}`,
    label: status ?? "plain",
    app: "loops",
    route: { pathname: "/loops", search: {} },
    ...(status === undefined ? {} : { status }),
  };
}

describe("palette domain filter projection", () => {
  it("Should map domain statuses onto sorted populated chips and keep unknown slugs [RA0301]", () => {
    expect(domainFilter(row("ready"))).toBe("ready");
    expect(domainFilter(row("in_progress"))).toBe("running");
    expect(domainFilter(row("needs_attention"))).toBe("needs-approval");
    expect(domainFilter(row("completed"))).toBe("done");
    expect(domainFilter(row("weird-state"))).toBe("weird-state");
    expect(domainFilter(row())).toBe("all");

    const chips = domainChips("Loops", [row("ready"), row("failed"), row()]);
    expect(chips.map(chip => chip.id)).toEqual(["all", "failed", "ready"]);
    const localized = domainChips("Loops", [row("ready"), row("failed"), row()], "pt-BR");
    expect(localized.map(chip => chip.id)).toEqual(chips.map(chip => chip.id));
    expect(localized.find(chip => chip.id === "ready")?.label).toBe("Pronto");
    expect(chips[0]?.count).toBe(3);
    expect(chips.find(chip => chip.id === "ready")?.count).toBe(1);
    expect(chips.find(chip => chip.id === "failed")?.count).toBe(1);
  });

  it("Should name empty states from loading, error, query, and filter [RA0301]", () => {
    expect(domainEmptyMessage("Loops", "", "all", true, null)).toBe("Loading loops…");
    expect(domainEmptyMessage("Loops", "", "all", false, "Loops unavailable")).toBe(
      "Loops unavailable"
    );
    expect(domainEmptyMessage("Loops", "auth", "all", false, null)).toBe("No loops match “auth”.");
    expect(domainEmptyMessage("Loops", "", "queued", false, null)).toBe("No loops are queued.");
    expect(domainEmptyMessage("Loops", "", "queued", false, null, "pt-BR")).toBe(
      "Nenhum resultado em loops com o filtro “na fila”."
    );
    expect(domainEmptyMessage("Loops", "", "all", false, null)).toBe("No loops yet.");
  });
});
