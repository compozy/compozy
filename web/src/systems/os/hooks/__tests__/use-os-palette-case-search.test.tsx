// Suite: case search of the command palette
// Invariant: the daemon decides what matches, so a case it returns for a URL stays in the results.
// Owning layer: use-os-palette-case-search.ts. Boundary OUT: ranking weights and the section frame.
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { renderHook, waitFor } from "@testing-library/react";
import { http, HttpResponse } from "msw";
import { setupServer } from "msw/node";
import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import type { ReactNode } from "react";
import { afterAll, afterEach, beforeAll, describe, expect, it } from "vitest";

import { ComputerScopeContext } from "@/lib/computer-scope-context";
import { caseSummaryFixture, casesPageFixture } from "@/systems/cases/mocks/case-fixtures";
import { handlers as profileHandlers } from "@/systems/profiles/mocks";

import type { CmdPaletteRankSignals } from "../../lib/cmd-palette-types";
import type { OsPaletteDomainContext } from "../../lib/os-palette-domain-context";
import { useOsPaletteCaseSection } from "../use-os-palette-case-search";

const server = setupServer(...profileHandlers);
const reads: URLSearchParams[] = [];

beforeAll(() => server.listen({ onUnhandledFrame: "error" }));
afterAll(() => server.close());
afterEach(() => {
  server.resetHandlers();
  reads.length = 0;
});

function serve(accessible = true) {
  const summary = caseSummaryFixture();
  server.use(
    http.get("*/api/cases", ({ request }) => {
      reads.push(new URL(request.url).searchParams);
      return HttpResponse.json(
        casesPageFixture({
          cases: [{ ...summary, origin: { ...summary.origin, accessible } }],
          total: 8,
        })
      );
    })
  );
}

const weights = JSON.parse(
  readFileSync(
    resolve(process.cwd(), "../internal/cmdpalette/testdata/ranking_weights_v1.json"),
    "utf8"
  )
);
const signals = { weights, usage: [], query_hits: [] } as unknown as CmdPaletteRankSignals;

function search(query: string, { rootEnabled = true, computer = "local" } = {}) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const context: OsPaletteDomainContext = {
    domainLimit: 6,
    open: true,
    profile: "default",
    query,
    rootEnabled,
    scope: { kind: "all" },
    scopedWorkspace: null,
    signals,
    workspaceId: null,
    workspaceNames: new Map(),
  };
  const wrapper = ({ children }: { children: ReactNode }) => (
    <ComputerScopeContext value={computer}>
      <QueryClientProvider client={client}>{children}</QueryClientProvider>
    </ComputerScopeContext>
  );
  return renderHook(() => useOsPaletteCaseSection(context), { wrapper });
}

describe("useOsPaletteCaseSection", () => {
  it.each(["build-1042", "Nightly build", "https://ci.example.test/builds/1042"])(
    "Should open the case that the daemon finds for %s",
    async query => {
      serve();
      const { result } = search(query);
      await waitFor(() => expect(result.current.rows).toHaveLength(1));
      expect(result.current.rows[0]).toMatchObject({
        label: "Nightly build fails on the test job",
        detail: "build-1042",
        app: "dashboard",
        route: { pathname: "/cases/case-1", search: {} },
      });
      expect(result.current.total).toBe(8);
      expect(reads[0]?.get("q")).toBe(query);
      expect(reads[0]?.get("stage")).toBe("all");
      expect(reads[0]?.get("limit")).toBe("6");
    }
  );

  it("Should not show the title or key of a case whose origin the reader cannot see", async () => {
    serve(false);
    const { result } = search("build-1042");
    await waitFor(() => expect(result.current.rows).toHaveLength(1));
    expect(result.current.rows[0]).toMatchObject({ label: "Origin not accessible" });
    expect(result.current.rows[0]?.detail).toBeUndefined();
  });

  it.each([
    ["the query is too short for a search", { rootEnabled: false }],
    ["the palette is over another computer", { computer: "cmp_other" }],
  ])("Should read nothing while %s", async (_name, options) => {
    serve();
    const { result } = search("build", options);
    expect(result.current).toMatchObject({ rows: [], loading: false, error: null });
    expect(reads).toHaveLength(0);
  });
});
