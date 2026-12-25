import { render } from "@testing-library/react";
import { useRef } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import {
  FIND_ACTIVE_HIGHLIGHT,
  FIND_HOST_ATTRIBUTE,
  FIND_MATCH_HIGHLIGHT,
  useSessionFindHighlights,
} from "../hooks/use-session-find-highlights";
import { collectFindRanges, locateFindTarget } from "../session-find-ranges";

// Suite: in-transcript find marks (task_08, S8).
// Invariant: the document-global highlight registry holds the union of every mounted
// viewport's ranges under the two shared names, so one conversation closing never erases
// another's marks; ranges are cut in the original text with the daemon's per-code-point folding
// (İ, final sigma, astral characters keep their UTF-16 offsets); the active marks are the
// first occurrence of each searched text in the active row; a jump target is located inside the
// matched part; content a
// row hosts but does not own (`data-find-skip`, a derived child's inherited conversation) is
// never a match nor a jump target (#1885 C4).
// Owning layer: assistant-ui highlight hook + find ranges. Canonical suite: this file.
// Boundary IN: rendered rows + searched texts. Boundary OUT: `CSS.highlights` (stubbed) and DOM ranges.

class HighlightStub {
  readonly ranges: Range[];
  constructor(...ranges: Range[]) {
    this.ranges = ranges;
  }
}

function registry(): Map<string, HighlightStub> {
  return (CSS as unknown as { highlights: Map<string, HighlightStub> }).highlights;
}

function rangesOf(name: string): string[] {
  return (registry().get(name)?.ranges ?? []).map(range => range.toString());
}

function Host({
  needles,
  activeMessageId,
  rows,
}: {
  needles: string[];
  activeMessageId: string | null;
  rows: { id: string; text: string }[];
}) {
  const contentRef = useRef<HTMLDivElement | null>(null);
  useSessionFindHighlights(contentRef, needles, activeMessageId);
  return (
    <div ref={contentRef}>
      {rows.map(row => (
        <div key={row.id} data-message-id={row.id}>
          {row.text}
        </div>
      ))}
    </div>
  );
}

describe("useSessionFindHighlights", () => {
  beforeEach(() => {
    vi.stubGlobal("Highlight", HighlightStub);
    vi.stubGlobal("CSS", { highlights: new Map<string, HighlightStub>() });
  });

  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("Should keep the other conversation's marks when one viewport closes", () => {
    const first = render(
      <Host
        needles={["lifecycle"]}
        activeMessageId="a-1"
        rows={[{ id: "a-1", text: "the lifecycle tests" }]}
      />
    );
    const second = render(
      <Host
        needles={["lifecycle"]}
        activeMessageId={null}
        rows={[{ id: "b-1", text: "a Lifecycle channel and the lifecycle tail" }]}
      />
    );
    expect(rangesOf(FIND_MATCH_HIGHLIGHT)).toEqual(["lifecycle", "Lifecycle", "lifecycle"]);
    expect(rangesOf(FIND_ACTIVE_HIGHLIGHT)).toEqual(["lifecycle"]);

    first.unmount();
    expect(rangesOf(FIND_MATCH_HIGHLIGHT)).toEqual(["Lifecycle", "lifecycle"]);
    expect(registry().has(FIND_ACTIVE_HIGHLIGHT)).toBe(false);

    second.unmount();
    expect(registry().has(FIND_MATCH_HIGHLIGHT)).toBe(false);
  });

  it("Should cut ranges in the original text under per-code-point folding", () => {
    render(
      <Host
        needles={["LIFECYCLE"]}
        activeMessageId="u-1"
        rows={[
          { id: "u-1", text: "İstanbul lifecycle" },
          { id: "u-2", text: "ΟΔΥΣΣΕΥΣ 🚀 lifecycle" },
        ]}
      />
    );
    expect(rangesOf(FIND_MATCH_HIGHLIGHT)).toEqual(["lifecycle", "lifecycle"]);
    expect(rangesOf(FIND_ACTIVE_HIGHLIGHT)).toEqual(["lifecycle"]);
  });

  it("Should mark each word of the active row one time as active when the words are apart", () => {
    render(
      <Host
        needles={["release", "notes"]}
        activeMessageId="a-1"
        rows={[
          { id: "a-1", text: "notes for the release, then more notes" },
          { id: "a-2", text: "another release" },
        ]}
      />
    );
    expect(rangesOf(FIND_MATCH_HIGHLIGHT)).toEqual(["release", "notes", "notes", "release"]);
    expect(rangesOf(FIND_ACTIVE_HIGHLIGHT)).toEqual(["release", "notes"]);
  });

  it("Should drop the marks with the query and locate a jump inside the matched part", () => {
    const view = render(
      <Host
        needles={["lifecycle"]}
        activeMessageId={null}
        rows={[{ id: "a-1", text: "lifecycle" }]}
      />
    );
    expect(registry().has(FIND_MATCH_HIGHLIGHT)).toBe(true);
    view.rerender(
      <Host needles={[]} activeMessageId={null} rows={[{ id: "a-1", text: "lifecycle" }]} />
    );
    expect(registry().has(FIND_MATCH_HIGHLIGHT)).toBe(false);

    const row = document.createElement("div");
    row.innerHTML =
      '<p>lifecycle in prose</p><div data-part-index="1"><span>tool</span> Lifecycle output</div>';
    expect(locateFindTarget(row, 1, ["lifecycle"])?.toString()).toBe("Lifecycle");
    expect(locateFindTarget(row, 0, ["lifecycle"])?.toString()).toBe("lifecycle");
    expect(locateFindTarget(row, null, ["lifecycle"])?.toString()).toBe("lifecycle");
    expect(locateFindTarget(row, 1, ["missing"])?.toString()).toBe("tool Lifecycle output");
    expect(locateFindTarget(row, null, ["missing"])).toBeNull();
  });

  // The highlight rules are scoped to the marked transcript, so a page with no search pays
  // nothing for them. Matches outside a marked root would not be visible.
  it("Should mark only the transcript that has a query", () => {
    const rows = [{ id: "a-1", text: "lifecycle" }];
    const searched = render(<Host needles={["lifecycle"]} activeMessageId={null} rows={rows} />);
    const idle = render(<Host needles={[]} activeMessageId={null} rows={rows} />);
    expect(searched.container.firstElementChild).toHaveAttribute(FIND_HOST_ATTRIBUTE);
    expect(idle.container.firstElementChild).not.toHaveAttribute(FIND_HOST_ATTRIBUTE);

    searched.rerender(<Host needles={["life"]} activeMessageId="a-1" rows={rows} />);
    expect(searched.container.firstElementChild).toHaveAttribute(FIND_HOST_ATTRIBUTE);
    searched.rerender(<Host needles={[]} activeMessageId={null} rows={rows} />);
    expect(searched.container.firstElementChild).not.toHaveAttribute(FIND_HOST_ATTRIBUTE);
  });

  it("Should never match or land inside content the row does not own", () => {
    const root = document.createElement("div");
    root.innerHTML =
      '<div data-message-id="child-1"><section data-find-skip=""><p>lifecycle from the source</p>' +
      '<div data-part-index="0">inherited lifecycle part</div></section>' +
      '<div data-part-index="0">own lifecycle part</div></div>';
    const { matches, active } = collectFindRanges(root, ["lifecycle"], "child-1");
    expect(matches.map(range => range.toString())).toEqual(["lifecycle"]);
    expect(active[0]?.startContainer.textContent).toBe("own lifecycle part");
    const row = root.querySelector<HTMLElement>("[data-message-id]")!;
    expect(locateFindTarget(row, 0, ["lifecycle"])?.startContainer.textContent).toBe(
      "own lifecycle part"
    );
  });
});
