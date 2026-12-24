// Suite: ways into a case from other screens
// Invariant: a link opens the case and the attempt that its screen shows, and names it for everyone.
// Boundary OUT: the reads behind the session row, which session-case-section.test.tsx owns.
import { screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { ProposalCaseLinks } from "../components/proposal-case-links";
import { SessionCaseChip } from "../components/session-case-chip";
import { caseSummaryFixture } from "../mocks/case-fixtures";
import type { ProposalCase } from "../types";
import { renderCases } from "./render-cases";

const picked = (index: number, id: string, title: string): ProposalCase => ({
  id,
  attempt_id: `attempt-${id}`,
  proposal_index: index,
  proposal_title: title,
});

describe("case chip of a session header", () => {
  it("Should open the one case at the attempt of the session", async () => {
    const first = caseSummaryFixture({ session_attempt_id: "attempt-9" });
    await renderCases("/", {
      ui: <SessionCaseChip cases={{ first, total: 1 }} sessionId="session-1" />,
    });
    const link = screen.getByRole("link", { name: "Case: Nightly build fails on the test job" });
    expect(link).toHaveTextContent("Case");
    expect(link).toHaveAttribute("href", "/cases/case-1?attempt=attempt-9&session=session-1");
  });

  it("Should count several cases and open the list of the session", async () => {
    await renderCases("/", {
      ui: (
        <SessionCaseChip cases={{ first: caseSummaryFixture(), total: 3 }} sessionId="session-1" />
      ),
    });
    expect(screen.getByRole("link", { name: "3 cases" })).toHaveAttribute(
      "href",
      "/cases?session=session-1"
    );
  });

  it("Should show nothing for a session with no case", async () => {
    await renderCases("/", { ui: <SessionCaseChip cases={null} sessionId="session-1" /> });
    expect(screen.queryByTestId("session-case-chip")).not.toBeInTheDocument();
  });

  it("Should not name a case whose origin the reader cannot see", async () => {
    const summary = caseSummaryFixture();
    const first = { ...summary, origin: { ...summary.origin, accessible: false } };
    await renderCases("/", {
      ui: <SessionCaseChip cases={{ first, total: 1 }} sessionId="session-1" />,
    });
    expect(screen.getByRole("link", { name: "Case: Origin not accessible" })).toBeInTheDocument();
  });
});

describe("Open case on a picked proposal", () => {
  it("Should open the case at the picked attempt", async () => {
    await renderCases("/", { ui: <ProposalCaseLinks cases={[picked(0, "a", "Fix the build")]} /> });
    const link = screen.getByRole("link", { name: "Open case: Fix the build" });
    expect(link).toHaveTextContent("Open case");
    expect(link).toHaveAttribute("href", "/cases/a?attempt=attempt-a");
  });

  it("Should name each proposal of a heartbeat, once for the cases of one batch", async () => {
    await renderCases("/", {
      ui: (
        <ProposalCaseLinks
          cases={[
            picked(0, "a", "Fix the build"),
            picked(0, "b", "Fix the build"),
            picked(1, "c", "Renew the key"),
          ]}
        />
      ),
    });
    expect(
      screen.getAllByRole("link").map(link => [link.textContent, link.getAttribute("href")])
    ).toEqual([
      ["Open case: Fix the build", "/cases/a?attempt=attempt-a"],
      ["Open case: Renew the key", "/cases/c?attempt=attempt-c"],
    ]);
  });
});
