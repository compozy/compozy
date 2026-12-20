import { describe, expect, it, vi } from "vitest";

const searchApi = vi.hoisted(() => ({
  calls: [] as Array<{
    mode: string;
    options: {
      indexes: () => Promise<
        Array<{
          id: string;
          title: string;
          description?: string;
          breadcrumbs?: string[];
          structuredData: unknown;
          url: string;
          tag: string;
        }>
      >;
    };
    requests: string[];
  }>,
}));

const mockedContent = vi.hoisted(() => ({
  posts: [
    {
      slug: "posts/introducing-site-search",
      title: "Introducing Site Search",
      description:
        "Restore CompozyOS search from the home shell and the docs shell with one runtime API.",
      excerpt:
        "Search now spans runtime docs, Loop references, blog entries, and changelog receipts.",
      toc: [
        {
          title: "Why the search broke",
          url: "#why-the-search-broke",
          items: [
            {
              title: "The client contract",
              url: "#the-client-contract",
              items: [],
            },
          ],
        },
      ],
      permalink: "/blog/introducing-site-search",
    },
  ],
  releases: [
    {
      version: "v0.3.0-beta.1",
      summary: "Runtime search now works from both the home shell and docs shell.",
      body: "### Runtime\n\nSearch spans runtime docs, Loop references, blog posts, and changelog entries.",
      headings: [{ id: "runtime", label: "Runtime", level: 3 }],
    },
  ],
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

vi.mock("@/lib/blog", () => ({
  allPosts: () => mockedContent.posts,
}));

vi.mock("@/lib/changelog/github-client", () => ({
  loadChangelogReleases: async () => ({ status: "ready", releases: mockedContent.releases }),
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
  createSearchAPI: (
    mode: string,
    options: { indexes: (typeof searchApi.calls)[number]["options"]["indexes"] }
  ) => {
    const call = { mode, options, requests: [] as string[] };
    searchApi.calls.push(call);

    return {
      GET: async (request: Request) => {
        call.requests.push(request.url);
        const query = new URL(request.url).searchParams.get("query");
        const indexes = await options.indexes();

        return Response.json({
          mode: "live",
          query,
          count: indexes.length,
        });
      },
      staticGET: async () =>
        Response.json({ mode: "static", count: (await options.indexes()).length }),
    };
  },
}));

describe("public search index", () => {
  it("indexes runtime docs, Loop references, blog posts, and changelog entries with stable route metadata", async () => {
    const { buildPublicSearchIndexes } = await import("@/lib/public-search-index");

    expect((await buildPublicSearchIndexes()).filter(index => index.tag !== "Marketplace")).toEqual(
      [
        {
          id: "/blog/introducing-site-search",
          title: "Introducing Site Search",
          description:
            "Restore CompozyOS search from the home shell and the docs shell with one runtime API.",
          breadcrumbs: ["Blog"],
          tag: "Blog",
          structuredData: {
            headings: [
              { id: "why-the-search-broke", content: "Why the search broke" },
              { id: "the-client-contract", content: "The client contract" },
            ],
            contents: [
              {
                heading: undefined,
                content:
                  "Restore CompozyOS search from the home shell and the docs shell with one runtime API.\n\nSearch now spans runtime docs, Loop references, blog entries, and changelog receipts.",
              },
              {
                heading: "why-the-search-broke",
                content: "Why the search broke",
              },
              {
                heading: "the-client-contract",
                content: "The client contract",
              },
            ],
          },
          url: "/blog/introducing-site-search",
        },
        {
          id: "/changelog/v0.3.0-beta.1",
          title: "v0.3.0-beta.1",
          description: "Runtime search now works from both the home shell and docs shell.",
          breadcrumbs: ["Changelog"],
          tag: "Changelog",
          structuredData: {
            headings: [{ id: "runtime", content: "Runtime" }],
            contents: [
              {
                heading: undefined,
                content:
                  "Runtime search now works from both the home shell and docs shell.\n\n### Runtime\n\nSearch spans runtime docs, Loop references, blog posts, and changelog entries.",
              },
            ],
          },
          url: "/changelog/v0.3.0-beta.1",
        },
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
      ]
    );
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
      const indexes = await buildPublicSearchIndexes();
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

  it("indexes every marketplace surface under the Marketplace group", async () => {
    const { buildPublicSearchIndexes } = await import("@/lib/public-search-index");
    const { extensionEntries, marketplaceEntryPath } = await import("@/lib/marketplace-catalog");
    const { bundledExtensions } = await import("@/lib/marketplace-bundled");
    const { marketplacePluginPath, marketplacePlugins } = await import("@/lib/marketplace-plugins");

    const marketplace = (await buildPublicSearchIndexes()).filter(
      index => index.tag === "Marketplace"
    );
    const urls = new Set(marketplace.map(index => index.url));

    expect(urls.has("/marketplace")).toBe(true);
    for (const entry of extensionEntries) {
      expect(urls.has(marketplaceEntryPath(entry))).toBe(true);
    }
    expect(marketplacePlugins.length).toBeGreaterThan(0);
    for (const entry of marketplacePlugins) {
      expect(urls.has(marketplacePluginPath(entry))).toBe(true);
    }
    expect(urls.has("/marketplace/skills")).toBe(false);
    expect(urls.has("/marketplace/mcp")).toBe(false);
    expect(urls.has("/marketplace/bridges")).toBe(false);
    for (const extension of bundledExtensions) {
      expect(urls.has(extension.path)).toBe(true);
    }
  });

  it("isolates translated docs, section filters and public URLs", async () => {
    const { buildPublicSearchIndexes } = await import("@/lib/public-search-index");
    const translated = await buildPublicSearchIndexes("pt-BR");
    expect(translated.filter(item => item.url.includes("/docs/"))).toEqual([
      expect.objectContaining({
        title: "Sessões",
        url: "/pt-BR/docs/sessions",
        tag: "Conceitos fundamentais",
        breadcrumbs: ["Conceitos fundamentais"],
      }),
    ]);
    expect(translated.every(item => item.url.startsWith("/pt-BR/"))).toBe(true);
    expect((await buildPublicSearchIndexes("en")).some(item => item.title === "Sessões")).toBe(
      false
    );
  });

  it("wires the live GET handler instead of the static export handler", async () => {
    const route = await import("@/app/api/search/route");
    expect(searchApi.calls).toHaveLength(1);
    expect(searchApi.calls[0]?.mode).toBe("advanced");

    const response = await route.GET(new Request("https://compozy.com/api/search?query=search"));

    await expect(response.json()).resolves.toMatchObject({
      mode: "live",
      query: "search",
    });
    expect(searchApi.calls[0]?.requests).toEqual(["https://compozy.com/api/search?query=search"]);
    await route.GET(new Request("https://compozy.com/api/search?query=sessao&locale=pt-BR"));
    const localizedIndex = await searchApi.calls[1]?.options.indexes();
    expect(localizedIndex?.find(item => item.title === "Sessões")?.url).toBe(
      "/pt-BR/docs/sessions"
    );
    await route.GET(new Request("https://compozy.com/api/search?query=outro&locale=pt-BR"));
    expect(searchApi.calls).toHaveLength(2);
  });
});
