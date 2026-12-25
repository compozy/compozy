// Suite: docs search palette queries
// Invariant: Search asks the canonical `/api/search/` route, a failed answer is reported as a
// failure (never as "no page matches") and is not cached, and retrying asks again.
//   While a section filter's answer loads, the previous answer's hits from other sections are
//   not offered, so Enter cannot open a page outside the picked section.
//   The page that a query names is the first row, from the navigation, before the route answers.
//   The palette never says "no page matches" while the route still searches.
// Boundary IN: useDocsSearch's requests and returned state; resultGroups' rows; the rows and the
//   status that the open palette shows.
// Boundary OUT: The search index and the palette's look.
import { LocaleProvider } from "@compozy/i18n/react";
import { act, fireEvent, render, renderHook, screen, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { DocsChromeContext } from "../docs-chrome-context";
import type { DocsFrameSection } from "../docs-frame";
import { DocsSearch } from "../docs-search";
import { resultGroups } from "../docs-search-results";
import { useDocsSearch, useWarmSearchIndex } from "../hooks/use-docs-search";

vi.mock("next/navigation", () => ({ useRouter: () => ({ push: vi.fn() }) }));

const concepts: DocsFrameSection = {
  id: "concepts",
  label: "Core concepts",
  count: 2,
  heads: ["sessions", "worktrees"],
  nodes: [
    { key: "/docs/sessions", name: "Sessions", url: "/docs/sessions" },
    { key: "/docs/worktrees", name: "Worktrees", url: "/docs/worktrees" },
  ],
};
const reference: DocsFrameSection = {
  id: "reference",
  label: "Reference",
  count: 4,
  heads: ["cli", "api"],
  nodes: [
    {
      key: "cli",
      name: "CLI",
      children: [
        { key: "/docs/cli/worktree", name: "compozy worktree", url: "/docs/cli/worktree" },
      ],
    },
    {
      key: "/docs/api",
      name: "API reference",
      url: "/docs/api",
      children: [
        { key: "/docs/api/sessions", name: "Sessions", url: "/docs/api/sessions" },
        { key: "/docs/api/worktrees", name: "Worktrees", url: "/docs/api/worktrees" },
      ],
    },
  ],
};
const sections = [concepts, reference];

const requests: string[] = [];

function answerWith(...responses: Array<() => Response>) {
  const queue = [...responses];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: URL) => {
      requests.push(url.pathname);
      const next = queue.shift();
      if (!next) throw new Error("unexpected search request");
      return next();
    })
  );
}

afterEach(() => {
  requests.length = 0;
  vi.unstubAllGlobals();
});

describe("useDocsSearch", () => {
  it("reports a failed answer, keeps it out of the cache and asks again on retry", async () => {
    answerWith(
      () => new Response("unavailable", { status: 503 }),
      () => Response.json([{ id: "a", url: "/docs/sessions", type: "page", content: "Sessions" }])
    );
    const { result } = renderHook(() => useDocsSearch("lifecycle", null));
    await waitFor(() => expect(result.current.failed).toBe(true));
    expect(result.current.hits).toEqual([]);
    expect(requests).toEqual(["/api/search/"]);

    act(() => result.current.retry());
    expect(result.current.loading).toBe(true);
    await waitFor(() => expect(result.current.hits.map(hit => hit.title)).toEqual(["Sessions"]));
    expect(result.current.failed).toBe(false);
    expect(requests).toEqual(["/api/search/", "/api/search/"]);
  });

  it("serves a query it already answered without asking again", async () => {
    answerWith(() =>
      Response.json([{ id: "b", url: "/docs/loops", type: "page", content: "Loops" }])
    );
    const first = renderHook(() => useDocsSearch("loops cache", null));
    await waitFor(() => expect(first.result.current.hits).toHaveLength(1));
    first.unmount();
    const again = renderHook(() => useDocsSearch("loops cache", null));
    expect(again.result.current).toMatchObject({ loading: false, failed: false });
    expect(again.result.current.hits.map(hit => hit.title)).toEqual(["Loops"]);
    expect(requests).toEqual(["/api/search/"]);
  });
});

describe("useWarmSearchIndex", () => {
  it("asks the route once for each language, when the palette opens", () => {
    const fetch = vi.fn(async (_url: URL) => Response.json([]));
    vi.stubGlobal("fetch", fetch);
    const wrapper = ({ children }: { children: ReactNode }) => (
      <LocaleProvider locale="pt-BR">{children}</LocaleProvider>
    );
    const palette = renderHook(({ open }) => useWarmSearchIndex(open), {
      initialProps: { open: false },
      wrapper,
    });
    expect(fetch).not.toHaveBeenCalled();
    for (const open of [true, false, true]) palette.rerender({ open });
    expect(fetch).toHaveBeenCalledTimes(1);
    expect(fetch.mock.calls[0]?.[0].href).toMatch(/\/api\/search\/\?locale=pt-BR$/);
  });
});

describe("resultGroups", () => {
  const staleHits = [
    { url: "/docs/sessions", title: "Sessions", excerpt: null, breadcrumbs: ["Core concepts"] },
    { url: "/docs/api/sessions", title: "Sessions", excerpt: null, breadcrumbs: ["Reference"] },
  ];
  const urlsOf = (query: string, picked: DocsFrameSection | null = null) =>
    resultGroups({ sections, suggested: [] }, query, staleHits, picked).map(group =>
      group.rows.map(row => row.url)
    );

  it("offers every section's hits without a filter", () => {
    expect(urlsOf("lifecycle")).toEqual([["/docs/sessions"], ["/docs/api/sessions"]]);
  });

  it("offers only the picked section's hits while the filtered answer is still loading", () => {
    expect(urlsOf("lifecycle", reference)).toEqual([["/docs/api/sessions"]]);
  });

  it("puts the page that the query names before the pages that the index found", () => {
    // Singular for a plural title, and the page for the topic before its command and its endpoints.
    expect(urlsOf("worktree")).toEqual([
      ["/docs/worktrees", "/docs/sessions"],
      ["/docs/cli/worktree", "/docs/api/worktrees", "/docs/api/sessions"],
    ]);
    // The section with the better name match comes first, so Enter opens it.
    expect(urlsOf("api")).toEqual([["/docs/api", "/docs/api/sessions"], ["/docs/sessions"]]);
    expect(urlsOf("api", concepts)).toEqual([["/docs/sessions"]]);
  });

  it("shows a translated page once when its name and the index both match", () => {
    const translated = [
      {
        ...concepts,
        nodes: [{ key: "/docs/sessions", name: "Sessões", url: "/docs/sessions" }],
      },
    ];
    const hits = [
      {
        url: "/pt-BR/docs/sessions",
        title: "Sessões",
        excerpt: "Inicie uma sessão",
        breadcrumbs: ["Conceitos fundamentais"],
      },
    ];
    const groups = resultGroups(
      { sections: translated, suggested: [] },
      "sessoes",
      hits,
      null,
      "pt-BR"
    );
    expect(groups.map(group => group.rows)).toEqual([
      [
        {
          url: "/docs/sessions",
          title: "Sessões",
          detail: "Inicie uma sessão",
          path: "Core concepts",
        },
      ],
    ]);
  });
});

describe("DocsSearch", () => {
  function openPalette() {
    // jsdom has no layout: the palette only needs these to exist.
    vi.stubGlobal(
      "ResizeObserver",
      class {
        observe() {}
        unobserve() {}
        disconnect() {}
      }
    );
    Element.prototype.getAnimations ??= () => [];
    Element.prototype.scrollIntoView ??= () => {};
    render(
      <DocsChromeContext
        value={{
          menu: false,
          search: true,
          openMenu: () => {},
          openSearch: () => {},
          close: () => {},
          searchOpener: { current: null },
        }}
      >
        <DocsSearch sections={sections} total={6} suggested={[]} icons={{}} />
      </DocsChromeContext>
    );
    return screen.getByRole("combobox");
  }

  it("shows the named pages before the route answers, and says when it still searches", () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(() => new Promise<Response>(() => {}))
    );
    const input = openPalette();
    fireEvent.change(input, { target: { value: "worktree" } });
    expect(screen.getAllByRole("option")[0]?.textContent).toContain("Worktrees");

    fireEvent.change(input, { target: { value: "a passage of a page" } });
    expect(screen.queryAllByRole("option")).toEqual([]);
    expect(screen.getByRole("status").textContent).toBe("Searching…");
  });

  it("keeps the named pages and offers a retry when the route fails", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async () => new Response("unavailable", { status: 503 }))
    );
    fireEvent.change(openPalette(), { target: { value: "worktrees" } });
    await waitFor(() => expect(screen.getByRole("button", { name: "Try again" })).toBeTruthy());
    expect(screen.getAllByRole("option")[0]?.textContent).toContain("Worktrees");
  });
});
