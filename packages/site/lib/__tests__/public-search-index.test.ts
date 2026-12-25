import { describe, expect, it, vi } from "vitest";

const searchApi = vi.hoisted(() => ({
  calls: [] as Array<{
    mode: string;
    options: {
      indexes: () => Array<{ title: string; url: string }>;
      search?: unknown;
      language?: string;
    };
    requests: string[];
  }>,
}));

const mockedContent = vi.hoisted(() => ({
  loopPages: [
    {
      url: "/docs/loops/reference/grammar",
      data: {
        title: "Implementation Status",
        description: "Understand the current Loop grammar.",
        structuredData: { headings: [{ content: "Current runtime" }] },
      },
    },
    {
      url: "/docs/loops/reference/validation",
      data: {
        title: "Loop Validation",
        description: "Validate an authored Loop definition.",
        structuredData: { headings: [{ content: "Test matrix" }] },
      },
    },
  ],
  runtimePages: [
    {
      url: "/docs/api/sessions",
      data: {
        title: "Sessions",
        description: "CompozyOS Sessions HTTP endpoints.",
        structuredData: { headings: [{ content: "List sessions" }] },
      },
    },
    {
      url: "/docs/sessions",
      data: {
        title: "Sessions",
        description: "The durable runtime unit CompozyOS creates, attaches, audits, and governs.",
        structuredData: { headings: [{ content: "Browse the session catalog" }] },
      },
    },
    {
      url: "/docs/cli/session/resume",
      data: {
        title: "compozy session resume",
        description: "Attach to a resumable session.",
        structuredData: { headings: [{ content: "Options" }] },
      },
    },
    {
      url: "/docs/use-cases/prepare-a-project-workspace",
      data: {
        title: "Prepare a Project Workspace",
        description: "Register a project workspace and run a first smoke-test session.",
        structuredData: { headings: [{ content: "Setup" }] },
      },
    },
    {
      url: "/docs/how-to-use-these-docs",
      data: {
        title: "How to Use These Docs",
        description: "Choose the right CompozyOS documentation path for your goal.",
        structuredData: { headings: [{ content: "Choose a path" }] },
      },
    },
  ],
}));

vi.mock("@/lib/source", () => ({
  portugueseSource: {
    getPages: () => [
      {
        url: "/docs/sessions",
        data: {
          title: "Sessões",
          description: "Inicie uma sessão",
          structuredData: { headings: [], contents: [] },
        },
      },
    ],
    getPage: () => undefined,
    pageTree: {
      name: "Documentação",
      children: [
        { type: "separator", name: "Conceitos fundamentais" },
        { type: "page", name: "Sessões", url: "/docs/sessions" },
      ],
    },
  },
  docsSource: {
    getPages: () => [...mockedContent.runtimePages, ...mockedContent.loopPages],
  },
}));

vi.mock("fumadocs-core/search/server", () => ({
  createSearchAPI: (mode: string, options: (typeof searchApi.calls)[number]["options"]) => {
    const call = { mode, options, requests: [] as string[] };
    searchApi.calls.push(call);

    return {
      search: async (query: string) => {
        call.requests.push(query);
        return [];
      },
      GET: async (request: Request) => {
        call.requests.push(request.url);
        const query = new URL(request.url).searchParams.get("query");

        return Response.json({ mode: "live", query, count: options.indexes().length });
      },
      staticGET: async () => Response.json({ mode: "static", count: options.indexes().length }),
    };
  },
}));

describe("public search index", () => {
  it("indexes the docs pages, and only them, with stable route metadata", async () => {
    const { buildPublicSearchIndexes } = await import("@/lib/public-search-index");

    expect(buildPublicSearchIndexes()).toEqual([
      {
        title: "Sessions",
        description: "CompozyOS Sessions HTTP endpoints.",
        structuredData: { headings: [{ content: "List sessions" }] },
        id: "/docs/api/sessions",
        url: "/docs/api/sessions",
        breadcrumbs: ["Reference", "API reference"],
        tag: "Reference",
      },
      {
        title: "compozy session resume",
        description: "Attach to a resumable session.",
        structuredData: { headings: [{ content: "Options" }] },
        id: "/docs/cli/session/resume",
        url: "/docs/cli/session/resume",
        breadcrumbs: ["Reference", "CLI reference", "Session"],
        tag: "Reference",
      },
      {
        title: "How to Use These Docs",
        description: "Choose the right CompozyOS documentation path for your goal.",
        structuredData: { headings: [{ content: "Choose a path" }] },
        id: "/docs/how-to-use-these-docs",
        url: "/docs/how-to-use-these-docs",
        breadcrumbs: ["Docs"],
        tag: "Docs",
      },
      {
        title: "Implementation Status",
        description: "Understand the current Loop grammar.",
        structuredData: { headings: [{ content: "Current runtime" }] },
        id: "/docs/loops/reference/grammar",
        url: "/docs/loops/reference/grammar",
        breadcrumbs: ["Automation", "Loops", "Reference"],
        tag: "Automation",
      },
      {
        title: "Loop Validation",
        description: "Validate an authored Loop definition.",
        structuredData: { headings: [{ content: "Test matrix" }] },
        id: "/docs/loops/reference/validation",
        url: "/docs/loops/reference/validation",
        breadcrumbs: ["Automation", "Loops", "Reference"],
        tag: "Automation",
      },
      {
        title: "Sessions",
        description: "The durable runtime unit CompozyOS creates, attaches, audits, and governs.",
        structuredData: { headings: [{ content: "Browse the session catalog" }] },
        id: "/docs/sessions",
        url: "/docs/sessions",
        breadcrumbs: ["Core concepts"],
        tag: "Core concepts",
      },
      {
        title: "Prepare a Project Workspace",
        description: "Register a project workspace and run a first smoke-test session.",
        structuredData: { headings: [{ content: "Setup" }] },
        id: "/docs/use-cases/prepare-a-project-workspace",
        url: "/docs/use-cases/prepare-a-project-workspace",
        breadcrumbs: ["Guides & examples", "Use cases"],
        tag: "Guides & examples",
      },
    ]);
  });

  it("indexes SDK reference pages, with one entry per method on a resource page", async () => {
    const { buildPublicSearchIndexes } = await import("@/lib/public-search-index");
    const { sdkReference } = await import("@/lib/sdk-reference");
    const sessions = sdkReference().resources.find(resource => resource.id === "sessions");
    const pages = [
      { url: "/docs/sdk", title: "SDK Reference" },
      { url: "/docs/sdk/prompt", title: "Prompt" },
      { url: "/docs/sdk/sessions", title: "Sessions" },
    ].map(({ url, title }) => ({
      url,
      data: { title, description: "", structuredData: { headings: [], contents: [] } },
    }));
    mockedContent.runtimePages.push(...pages);
    try {
      const indexes = buildPublicSearchIndexes();
      const byUrl = new Map(indexes.map(index => [index.url, index]));
      for (const { url } of pages) expect(byUrl.get(url)?.tag).toBe("Reference");
      expect(byUrl.get("/docs/sdk")?.breadcrumbs).toEqual(["Reference"]);
      expect(byUrl.get("/docs/sdk/prompt")?.breadcrumbs).toEqual(["Reference", "SDK reference"]);
      const resource = byUrl.get("/docs/sdk/sessions")?.structuredData;
      expect(resource?.headings.map(heading => heading.id)).toEqual(
        sessions?.ops.map(method => method.id)
      );
      expect(resource?.contents).toContainEqual({
        heading: "listSessions",
        content: expect.stringContaining("ListSessions"),
      });
    } finally {
      mockedContent.runtimePages.splice(-pages.length);
    }
  });

  it("isolates translated docs, section filters and public URLs", async () => {
    const { buildPublicSearchIndexes } = await import("@/lib/public-search-index");
    expect(buildPublicSearchIndexes("pt-BR")).toEqual([
      expect.objectContaining({
        title: "Sessões",
        url: "/pt-BR/docs/sessions",
        tag: "Conceitos fundamentais",
        breadcrumbs: ["Conceitos fundamentais"],
      }),
    ]);
    expect(buildPublicSearchIndexes("en").some(item => item.title === "Sessões")).toBe(false);
  });

  it("answers each language from one live index that keeps room for many pages", async () => {
    const route = await import("@/app/api/search/route");
    const get = (query: string) =>
      route.GET(new Request(`https://compozy.com/api/search?${query}`));
    expect(searchApi.calls).toEqual([]);

    const response = await get("query=search");
    await expect(response.json()).resolves.toMatchObject({ mode: "live", query: "search" });
    expect(searchApi.calls).toHaveLength(1);
    const [english] = searchApi.calls;
    expect(english?.mode).toBe("advanced");
    expect(english?.requests).toEqual(["https://compozy.com/api/search?query=search"]);
    // One passage for each page: with the default of eight, seven pages can fill the answer.
    expect(english?.options.search).toEqual({
      limit: 60,
      groupBy: { properties: ["page_id"], maxResult: 1 },
    });

    await get("query=sessao&locale=pt-BR");
    await get("query=outro&locale=pt-BR");
    await get("query=again");
    expect(searchApi.calls).toHaveLength(2);
    const portuguese = searchApi.calls[1]?.options;
    expect(portuguese?.language).toBe("portuguese");
    expect(portuguese?.search).toEqual(english?.options.search);
    expect(portuguese?.indexes().map(item => item.url)).toEqual(["/pt-BR/docs/sessions"]);
  });

  it("lets the CDN keep an answer, and never the request that prepares the index", async () => {
    const route = await import("@/app/api/search/route");
    const answer = await route.GET(new Request("https://compozy.com/api/search?query=mcp"));
    expect(answer.headers.get("cache-control")).toMatch(/^public, max-age=0, s-maxage=\d+/);

    const prepared = await route.GET(new Request("https://compozy.com/api/search"));
    expect(prepared.headers.get("cache-control")).toBe("no-store");
    await expect(prepared.json()).resolves.toEqual([]);
    expect(searchApi.calls[0]?.requests.at(-1)).toBe("docs");
  });
});
