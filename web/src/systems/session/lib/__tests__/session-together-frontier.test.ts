// Suite: Shared Together source frontier-readiness and cursor-chain validation helpers (_spec.md:224, US-009.AC-2)
// Invariant:
//   1. An active online source with an unsettled first page has an unknown frontier (never exhausted).
//   2. Settled heads (including empty exhausted pages), offline/non-online sources, and failed/denied
//      sources all have known frontiers so healthy siblings can emit or release as partial.
//   3. On refetch, any continuation page whose request cursor no longer matches its refreshed
//      predecessor's next_cursor truncates the stale tail and rebuilds from the refreshed predecessor.
// Owning layer: lib (systems/session/lib)
import { describe, expect, it } from "vitest";

import {
  areAllTogetherSourceFrontiersKnown,
  isTogetherSourceFrontierKnown,
  validateTogetherCursorChain,
} from "../session-together-frontier";

describe("isTogetherSourceFrontierKnown / areAllTogetherSourceFrontiersKnown", () => {
  it("Should block only on active online sources whose first page has not yet settled", () => {
    expect(
      isTogetherSourceFrontierKnown({ online: true, failed: false, hasSettledHead: false })
    ).toBe(false);
    expect(
      isTogetherSourceFrontierKnown({ online: true, failed: false, hasSettledHead: true })
    ).toBe(true);
    expect(
      isTogetherSourceFrontierKnown({ online: true, failed: true, hasSettledHead: false })
    ).toBe(true);
    expect(
      isTogetherSourceFrontierKnown({ online: false, failed: false, hasSettledHead: false })
    ).toBe(true);

    expect(
      areAllTogetherSourceFrontiersKnown([
        { online: true, failed: false, hasSettledHead: true },
        { online: true, failed: false, hasSettledHead: false },
      ])
    ).toBe(false);
    expect(
      areAllTogetherSourceFrontiersKnown([
        { online: true, failed: false, hasSettledHead: true },
        { online: true, failed: true, hasSettledHead: false },
        { online: false, failed: false, hasSettledHead: false },
      ])
    ).toBe(true);
  });
});

describe("validateTogetherCursorChain", () => {
  it("Should keep matching cursor chains intact and rebuild from the first mismatched predecessor", () => {
    expect(
      validateTogetherCursorChain([
        { cursor: undefined, settled: true, hasMore: true, nextCursor: "cur-R50" },
        { cursor: "cur-R50", settled: true, hasMore: false, nextCursor: null },
      ])
    ).toEqual({ validPageCount: 2, mismatched: false, nextCursors: ["cur-R50"] });

    // Refreshed page 1 shifts boundary from cur-R50 to cur-R49 -> drop stale tail & rebuild from cur-R49.
    expect(
      validateTogetherCursorChain([
        { cursor: undefined, settled: true, hasMore: true, nextCursor: "cur-R49" },
        { cursor: "cur-R50", settled: true, hasMore: false, nextCursor: null },
        { cursor: "cur-R100", settled: true, hasMore: false, nextCursor: null },
      ])
    ).toEqual({ validPageCount: 1, mismatched: true, nextCursors: ["cur-R49"] });

    // Refreshed page 1 now fits everything (hasMore: false) -> drop stale tail with no replacement.
    expect(
      validateTogetherCursorChain([
        { cursor: undefined, settled: true, hasMore: false, nextCursor: null },
        { cursor: "cur-R50", settled: true, hasMore: false, nextCursor: null },
      ])
    ).toEqual({ validPageCount: 1, mismatched: true, nextCursors: [] });

    // Unsettled replacement page 2 matching cur-R49 stays mounted while loading.
    expect(
      validateTogetherCursorChain([
        { cursor: undefined, settled: true, hasMore: true, nextCursor: "cur-R49" },
        { cursor: "cur-R49", settled: false, hasMore: false, nextCursor: null },
      ])
    ).toEqual({ validPageCount: 1, mismatched: false, nextCursors: ["cur-R49"] });
  });
});
