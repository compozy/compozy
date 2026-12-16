// Suite: Shared Together source frontier-readiness predicate (_spec.md:224, US-009.AC-2)
// Invariant:
//   1. An active online source with an unsettled first page has an unknown frontier (never exhausted).
//   2. Settled heads (including empty exhausted pages), offline/non-online sources, and failed/denied
//      sources all have known frontiers so healthy siblings can emit or release as partial.
// Owning layer: lib (systems/session/lib)
import { describe, expect, it } from "vitest";

import {
  areAllTogetherSourceFrontiersKnown,
  isTogetherSourceFrontierKnown,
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
