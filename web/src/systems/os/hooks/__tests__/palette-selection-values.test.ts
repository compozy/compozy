// Suite: palette selection keys
// Invariant: selection values are derived from rowSources plus the fallback row, the row that
// shows all results after the results themselves, then the search for a file and the wider search,
// which stays last.
// Boundary IN: paletteSelectionValues.
// Boundary OUT: action-panel subject resolution.
import { describe, expect, it } from "vitest";

import { paletteSelectionValues } from "../os-palette-selection-values";

describe("palette selection values", () => {
  it("Should derive keys from row sources and add only the rows that act on the text [RA0302]", () => {
    const values = paletteSelectionValues({
      rowSources: {
        commands: [{ id: "window.close" }],
        sessions: [{ sessionId: "s1" }],
        messages: [
          { sessionId: "s2", find: { text: "retry", sequence: 4 } },
          { sessionId: "s2", computerId: "cmp_studio", find: { text: "retry", sequence: 9 } },
        ],
        tabs: [{ windowId: "w1" }],
        worktrees: [{ key: "wt1" }],
        domainRows: [{ key: "task:1" }],
        linkRows: ["session-link"],
      },
      fallback: { value: "ask:general" },
      canShowAllResults: true,
      searchedFile: "retry.ts",
      canSearchAllProjects: true,
    });

    expect(values).toEqual([
      "window.close",
      "ask:general",
      "session-link",
      "session:s1",
      "message:s2",
      "message:cmp_studio%00s2",
      "show-all-results",
      "tab:w1",
      "worktree:wt1",
      "task:1",
      "sessions-that-used",
      "search-all-projects",
    ]);
  });
});
