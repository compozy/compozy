// Invariant (#2136): a Pinned row's location line names only the segments that apply (project
// folder › project › session folder), the project only where the list reads every project, the
// project folder only beside its project, and no line at all when nothing applies.
// Owning layer: lib (systems/session/lib).
import { describe, expect, it } from "vitest";

import { sessionRowLocation, sessionRowLocationText } from "../session-row-location";

const project = { kind: "project" as const, name: "compozy" };

describe("sessionRowLocation", () => {
  it.each([
    {
      name: "all three segments in All projects",
      input: { project, workspaceFolder: "Clients", sessionFolder: "Releases" },
      expected: { workspaceFolder: "Clients", project, sessionFolder: "Releases" },
      text: "Clients › compozy › Releases",
    },
    {
      name: "no project folder for a project outside one",
      input: { project, workspaceFolder: undefined, sessionFolder: "Releases" },
      expected: { project, sessionFolder: "Releases" },
      text: "compozy › Releases",
    },
    {
      name: "no session folder for a session outside one",
      input: { project, workspaceFolder: "Clients", sessionFolder: "" },
      expected: { workspaceFolder: "Clients", project },
      text: "Clients › compozy",
    },
    {
      name: "only the session folder where the project is implicit",
      input: { project: undefined, workspaceFolder: "Clients", sessionFolder: "Releases" },
      expected: { sessionFolder: "Releases" },
      text: "Releases",
    },
  ])("Should name $name", ({ input, expected, text }) => {
    const location = sessionRowLocation(input);
    expect(location).toEqual(expected);
    expect(sessionRowLocationText(location!)).toBe(text);
  });

  it("Should show no line in a single-project list for a session outside any folder", () => {
    expect(
      sessionRowLocation({
        project: undefined,
        workspaceFolder: "Clients",
        sessionFolder: undefined,
      })
    ).toBeUndefined();
  });
});
