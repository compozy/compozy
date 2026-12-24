import { screen, waitFor } from "@testing-library/react";
import { http, HttpResponse } from "msw";
import { setupServer } from "msw/node";
import { afterAll, afterEach, beforeAll, describe, expect, it } from "vitest";

import { ComputerScopeContext } from "@/lib/computer-scope-context";
import { handlers as profileHandlers } from "@/systems/profiles/mocks";

import { SessionCaseSection } from "../components/session-case-section";
import { caseSummaryFixture, casesPageFixture } from "../mocks/case-fixtures";
import type { CasesPage } from "../types";
import { renderCases } from "./render-cases";

const server = setupServer(...profileHandlers);
const reads: URLSearchParams[] = [];

beforeAll(() => server.listen({ onUnhandledFrame: "error" }));
afterAll(() => server.close());
afterEach(() => {
  server.resetHandlers();
  reads.length = 0;
});

function serve(page: CasesPage | "error") {
  server.use(
    http.get("*/api/cases", ({ request }) => {
      reads.push(new URL(request.url).searchParams);
      return page === "error"
        ? HttpResponse.json({ error: "forbidden" }, { status: 403 })
        : HttpResponse.json(page);
    })
  );
}

const section = () => <SessionCaseSection sessionId="session-1" />;

describe("session inspector case row (WT-009)", () => {
  it("Should open the one case of a session at that session's attempt", async () => {
    serve(casesPageFixture());
    await renderCases("/", { ui: section() });

    const link = await screen.findByRole("link", { name: "Nightly build fails on the test job" });
    expect(link).toHaveAttribute("href", "/cases/case-1?session=session-1");
    expect(screen.getByText("In progress")).toBeInTheDocument();
    expect(reads[0]?.get("session_id")).toBe("session-1");
    expect(reads[0]?.get("stage")).toBe("all");
    expect(reads[0]?.get("profile")).toBe("default");
  });

  it("Should name the attempt of the session, which may be past the first page", async () => {
    serve(casesPageFixture({ cases: [caseSummaryFixture({ session_attempt_id: "attempt-9" })] }));
    await renderCases("/", { ui: section() });

    const link = await screen.findByRole("link", { name: "Nightly build fails on the test job" });
    const href = new URL(link.getAttribute("href") ?? "", "http://localhost");
    expect(href.searchParams.get("attempt")).toBe("attempt-9");
    expect(href.searchParams.get("session")).toBe("session-1");
  });

  it("Should open the list narrowed to the session when it worked on several cases", async () => {
    serve(
      casesPageFixture({
        cases: [caseSummaryFixture(), caseSummaryFixture({ id: "case-2" })],
        total: 3,
      })
    );
    await renderCases("/", { ui: section() });

    const link = await screen.findByRole("link", { name: "3 cases" });
    expect(link).toHaveAttribute("href", "/cases?session=session-1");
  });

  it("Should read no local case for a session of another computer", async () => {
    serve(casesPageFixture());
    await renderCases("/", {
      ui: (
        <>
          <ComputerScopeContext value="cmp_other">
            <SessionCaseSection sessionId="session-remote" />
          </ComputerScopeContext>
          {section()}
        </>
      ),
    });

    expect(await screen.findAllByTestId("session-inspector-case")).toHaveLength(1);
    expect(reads.map(read => read.get("session_id"))).toEqual(["session-1"]);
  });

  it("Should show nothing when the session worked on no case", async () => {
    serve(casesPageFixture({ cases: [], total: 0 }));
    await renderCases("/", { ui: section() });

    await waitFor(() => expect(reads).toHaveLength(1));
    expect(screen.queryByTestId("session-inspector-case")).toBeNull();
  });

  it("Should show nothing when the reader may not see the cases", async () => {
    serve("error");
    await renderCases("/", { ui: section() });

    await waitFor(() => expect(reads).toHaveLength(1));
    expect(screen.queryByTestId("session-inspector-case")).toBeNull();
  });

  it("Should name a case whose origin the reader cannot see without its title", async () => {
    const summary = caseSummaryFixture();
    serve(
      casesPageFixture({
        cases: [{ ...summary, origin: { ...summary.origin, accessible: false } }],
      })
    );
    await renderCases("/", { ui: section() });

    expect(await screen.findByRole("link", { name: "Origin not accessible" })).toBeInTheDocument();
    expect(screen.queryByText("Nightly build fails on the test job")).toBeNull();
  });
});
