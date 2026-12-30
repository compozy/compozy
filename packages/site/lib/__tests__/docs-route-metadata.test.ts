import { render } from "@testing-library/react";
import type { ReactNode } from "react";
import { describe, expect, it, vi } from "vitest";
import type { DocsPageSchemaInput } from "@/components/seo/structured-data";

const mockedPageRender = vi.hoisted(() => ({
  mastheads: [] as Array<{ markdownUrl?: string; githubUrl?: string }>,
  schemas: [] as DocsPageSchemaInput[],
}));

const mockedDocs = vi.hoisted(() => {
  function createDocs(
    pages: Array<{
      slugs: string[];
      url: string;
      path: string;
      title: string;
      description: string;
      sectionLabel?: string;
      source?: string;
    }>
  ) {
    return {
      generateParams: () => pages.map(page => ({ slug: page.slugs })),
      getPage: (slug: string[]) => {
        const page = pages.find(candidate => candidate.slugs.join("/") === slug.join("/"));
        return page
          ? {
              ...page,
              data: {
                ...page,
                body: () => null,
                toc: [],
                // What `lib/docs-collection.ts` compiles into each page module.
                _exports: { rawSource: page.source ?? "Body text" },
                getText: async () => page.source ?? "Body text",
              },
            }
          : null;
      },
    };
  }

  const command =
    "## compozy session\n\nSessions\n\n```\ncompozy session [flags]\n```\n\n### Options\n\n```\n  -h, --help   help for session\n```\n";
  const browserOpenCommand =
    "## compozy browser open\n\nOpen a tab in this project or User. Use ephemeral for a private tab. If no window can show a desktop tab, it returns with state dormant. Select it to load the page.\n\n```\ncompozy browser open [url] [flags]\n```\n\n### Options\n\n```\n  -h, --help   help for open\n```\n";

  const docsPages = [
    {
      slugs: [],
      url: "/docs",
      path: "index.mdx",
      title: "Overview",
      description: "Understand CompozyOS and choose the right docs path.",
    },
    {
      slugs: ["how-to-use-these-docs"],
      url: "/docs/how-to-use-these-docs",
      path: "how-to-use-these-docs.mdx",
      title: "How to Use These Docs",
      description: "Choose the right CompozyOS docs path for your goal.",
    },
    {
      slugs: ["loops"],
      url: "/docs/loops",
      path: "loops/index.mdx",
      title: "Loops",
      description: "Author and inspect deterministic CompozyOS Loops.",
      sectionLabel: "Automation",
    },
    {
      slugs: ["loops", "reference"],
      url: "/docs/loops/reference-model",
      path: "loops/reference-model.mdx",
      title: "Loop Reference",
      description: "Understand the public Loop reference.",
      sectionLabel: "Automation",
    },
    {
      slugs: ["loops", "reference", "grammar"],
      url: "/docs/loops/reference/grammar",
      path: "loops/reference/grammar.mdx",
      title: "Implementation Status",
      description: "Understand the current Loop grammar.",
      sectionLabel: "Automation",
    },
    {
      slugs: ["sessions"],
      url: "/docs/sessions",
      path: "sessions/index.mdx",
      title: "Sessions",
      description: "Start, stop and resume agent sessions.",
      sectionLabel: "Core concepts",
    },
    {
      slugs: ["cli"],
      url: "/docs/cli",
      path: "cli/index.mdx",
      title: "CLI Reference",
      description: "Generated command reference for the CompozyOS CLI.",
      sectionLabel: "Reference",
    },
    {
      slugs: ["cli", "session"],
      url: "/docs/cli/session",
      path: "cli/session/index.mdx",
      title: "compozy session",
      description: "Manage sessions",
      sectionLabel: "Reference",
      source: `${command}\n## Subcommands\n\n| [compozy session list](/docs/cli/session/list) | List sessions |\n`,
    },
    {
      slugs: ["cli", "session", "list"],
      url: "/docs/cli/session/list",
      path: "cli/session/list.mdx",
      title: "compozy session list",
      description: "List sessions",
      sectionLabel: "Reference",
      source: command,
    },
    {
      slugs: ["cli", "browser", "open"],
      url: "/docs/cli/browser/open",
      path: "cli/browser/open.mdx",
      title: "compozy browser open",
      description:
        "Open a tab in this project or User. Use ephemeral for a private tab. If no window can show a desktop tab, it returns with state dormant. Select it to load the page.",
      sectionLabel: "Reference",
      source: browserOpenCommand,
    },
    {
      slugs: ["api"],
      url: "/docs/api",
      path: "api/index.mdx",
      title: "API Reference",
      description: "Every HTTP and SSE endpoint of the daemon.",
      sectionLabel: "Reference",
    },
    {
      slugs: ["sdk"],
      url: "/docs/sdk",
      path: "sdk/index.mdx",
      title: "SDK Reference",
      description: "Typed TypeScript and Go clients.",
      sectionLabel: "Reference",
    },
    {
      slugs: ["api", "sessions"],
      url: "/docs/api/sessions",
      path: "api/sessions.mdx",
      title: "Sessions",
      description: "CompozyOS Sessions HTTP endpoints.",
      sectionLabel: "Reference",
      source:
        '<OpenAPIPage document="compozy" operations={[{"path":"/api/sessions","method":"get"}]} />',
    },
    {
      slugs: ["api", "agents"],
      url: "/docs/api/agents",
      path: "api/agents.mdx",
      title: "Agents",
      description: "CompozyOS Agents HTTP endpoints.",
      sectionLabel: "Reference",
      source:
        '<OpenAPIPage document="compozy" operations={[{"path":"/api/agents","method":"get"},{"path":"/api/agents","method":"post"}]} />',
    },
    {
      slugs: ["sdk", "sessions"],
      url: "/docs/sdk/sessions",
      path: "sdk/sessions.mdx",
      title: "Sessions",
      description: "Methods on the Sessions resource.",
      sectionLabel: "Reference",
      source: '<SdkResource id="sessions" />',
    },
    {
      slugs: ["tools", "reference"],
      url: "/docs/tools/reference",
      path: "tools/reference/index.mdx",
      title: "Native tools",
      description: "Find a native tool by its toolset.",
      sectionLabel: "Reference",
    },
    {
      slugs: ["tools", "reference", "agents"],
      url: "/docs/tools/reference/agents",
      path: "tools/reference/agents.mdx",
      title: "compozy__agents",
      description: "Native tool IDs, inputs, risk and approval under approve-reads.",
      sectionLabel: "Reference",
      source: "## `compozy__agent_instance_unarchive`\n\nRestore an archived always-on instance.\n",
    },
    {
      slugs: ["tools", "reference", "browser"],
      url: "/docs/tools/reference/browser",
      path: "tools/reference/browser.mdx",
      title: "compozy__browser",
      description: "Native tool IDs, inputs, risk and approval under approve-reads.",
      sectionLabel: "Reference",
      source:
        "## `compozy__browser_act`\n\nAct on a page.\n\n## `compozy__browser_open`\n\nOpen a tab.\n",
    },
  ];

  return {
    docsPages,
    docsSource: createDocs(docsPages),
  };
});

vi.mock("@/lib/source", () => ({
  docsSource: mockedDocs.docsSource,
  portugueseSource: mockedDocs.docsSource,
}));

vi.mock("@/components/docs/docs-masthead", () => ({
  DocsMasthead: (props: { actions: { markdownUrl?: string; githubUrl?: string } }) => {
    mockedPageRender.mastheads.push(props.actions);
    return null;
  },
  DocsPager: () => null,
}));

vi.mock("@/components/docs/docs-toc", () => ({
  DocsPageFrame: ({ children }: { children?: ReactNode }) => children,
  DocsTocDisclosure: () => null,
}));

vi.mock("@/lib/docs-shell", () => {
  const shell = {
    total: mockedDocs.docsPages.length,
    sections: [],
    tabs: [],
    pages: [],
    byUrl: new Map(
      mockedDocs.docsPages.map(page => [
        page.url,
        {
          url: page.url,
          title: page.title,
          description: page.description,
          section: page.sectionLabel
            ? {
                id: page.sectionLabel.toLowerCase(),
                label: page.sectionLabel,
                count: 1,
                href: page.url,
                heads: [],
                nodes: [],
              }
            : null,
          trail: [],
          node: { key: page.url, name: page.title, url: page.url },
        },
      ])
    ),
  };
  return {
    getDocsShell: () => shell,
    neighboursOf: () => ({ previous: null, next: null }),
  };
});

vi.mock("@/components/seo/structured-data", () => ({
  DocsPageJsonLd: (props: DocsPageSchemaInput) => {
    mockedPageRender.schemas.push(props);
    return null;
  },
}));

vi.mock("@/mdx-components", () => ({
  getMDXComponents: () => ({}),
}));

vi.mock("@/lib/openapi", () => ({
  openapi: { preloadOpenAPIPage: vi.fn() },
  portugueseOpenapi: { preloadOpenAPIPage: vi.fn() },
}));

import {
  default as DocsRoutePage,
  generateMetadata as generateDocsMetadata,
  generateStaticParams as generateDocsStaticParams,
} from "@/app/[locale]/docs/[[...slug]]/page";

function pageProps(slug: string[]) {
  return {
    params: Promise.resolve({ slug }),
  };
}

describe("docs route metadata", () => {
  it("generates static params for the whole /docs tree from the docs source", async () => {
    await expect(generateDocsStaticParams()).resolves.toEqual(
      mockedDocs.docsPages.map(page => ({ slug: page.slugs }))
    );
  });

  it("publishes canonical docs metadata from docs frontmatter", async () => {
    const generated: Record<string, { title?: string; description: string }> = {
      "/docs/api/sessions": {
        title: "Sessions — API Reference",
        description:
          "1 HTTP endpoint for CompozyOS Sessions: parameters, request bodies, and response schemas.",
      },
      "/docs/api/agents": {
        title: "Agents — API Reference",
        description:
          "2 HTTP endpoints for CompozyOS Agents: parameters, request bodies, and response schemas.",
      },
      "/docs/sdk/sessions": {
        title: "Sessions — SDK Reference",
        description:
          "Methods on the Sessions resource. Reference for the CompozyOS TypeScript and Go clients: options, return types, and examples.",
      },
      "/docs/cli/session": {
        description:
          "Manage sessions. Reference for the compozy session commands: subcommands, options, and output formats.",
      },
      "/docs/cli/session/list": {
        description:
          "List sessions. Reference for the compozy session list command: usage, options, and output formats.",
      },
      "/docs/cli/browser/open": {
        description:
          "compozy browser open: Open a tab in this project or User. Use ephemeral for a private tab. If no window can show a desktop tab, it returns with state dormant.",
      },
      "/docs/tools/reference/agents": {
        title: "compozy__agents — Native tools",
        description:
          "compozy__agents: 1 native CompozyOS tool with input fields, risk level, and approve-reads approval policy.",
      },
      "/docs/tools/reference/browser": {
        title: "compozy__browser — Native tools",
        description:
          "compozy__browser: 2 native CompozyOS tools with input fields, risk levels, and approve-reads approval policy.",
      },
    };
    const titles = new Set<unknown>();
    const descriptions = new Set<unknown>();
    for (const page of mockedDocs.docsPages) {
      const metadata = await generateDocsMetadata(pageProps(page.slugs));
      titles.add(metadata.title);
      descriptions.add(metadata.description);
      const { title, description } = { ...page, ...generated[page.url] };

      expect(metadata.title, page.url).toBe(title);
      expect(metadata.description, page.url).toBe(description);
      expect((metadata.description ?? "").length, page.url).toBeLessThanOrEqual(160);
      expect(metadata.alternates?.canonical, page.url).toBe(`${page.url}/`);
      expect(metadata.alternates?.types, page.url).toEqual({
        "text/markdown": `/llms.mdx/docs/${page.slugs.map(slug => `${slug}/`).join("")}`,
      });
      expect(metadata.robots, page.url).toEqual({
        index: true,
        follow: true,
        googleBot: {
          index: true,
          follow: true,
          "max-image-preview": "large",
          "max-snippet": -1,
        },
      });
      expect(metadata.openGraph, page.url).toMatchObject({
        type: page.url === "/docs" ? "website" : "article",
        title,
        description,
        url: `https://compozy.com${page.url}/`,
      });
      expect(metadata.twitter?.title, page.url).toBe(title);
      expect(metadata.twitter?.description, page.url).toBe(description);
    }
    expect(titles.size, "two pages share a title").toBe(mockedDocs.docsPages.length);
    expect(descriptions.size, "two pages share a description").toBe(mockedDocs.docsPages.length);
  });

  it("does not publish metadata for unknown docs routes", async () => {
    await expect(generateDocsMetadata(pageProps(["missing-docs-page"]))).rejects.toThrow(
      "NEXT_HTTP_ERROR_FALLBACK;404"
    );
  });

  it("uses resolved titles, real English breadcrumbs, and CollectionPage vs TechArticle JSON-LD", async () => {
    mockedPageRender.mastheads.length = 0;
    mockedPageRender.schemas.length = 0;

    render(await DocsRoutePage(pageProps([])));
    expect(mockedPageRender.schemas.at(-1)).toMatchObject({
      locale: "en",
      path: "/docs",
      title: "Overview",
      isHome: true,
      breadcrumbs: [
        { name: "Home", path: "/" },
        { name: "Docs", path: "/docs/" },
      ],
    });

    render(await DocsRoutePage(pageProps(["loops", "reference"])));
    expect(mockedPageRender.mastheads.at(-1)?.markdownUrl).toBe("/llms.mdx/docs/loops/reference/");
    expect(mockedPageRender.schemas.at(-1)).toMatchObject({
      locale: "en",
      path: "/docs/loops/reference-model",
      title: "Loop Reference",
      isHome: false,
      articleSection: "Automation",
      imageUrl: "/og/docs/loops/reference-model/image.png",
      breadcrumbs: [
        { name: "Home", path: "/" },
        { name: "Docs", path: "/docs/" },
        { name: "Loops", path: "/docs/loops/" },
        { name: "Loop Reference", path: "/docs/loops/reference-model/" },
      ],
    });

    render(await DocsRoutePage(pageProps(["cli", "session", "list"])));
    expect(mockedPageRender.schemas.at(-1)).toMatchObject({
      isHome: false,
      articleSection: "Reference",
      breadcrumbs: [
        { name: "Home", path: "/" },
        { name: "Docs", path: "/docs/" },
        { name: "CLI Reference", path: "/docs/cli/" },
        { name: "compozy session", path: "/docs/cli/session/" },
        { name: "compozy session list", path: "/docs/cli/session/list/" },
      ],
    });

    render(await DocsRoutePage(pageProps(["api", "sessions"])));
    expect(mockedPageRender.schemas.at(-1)).toMatchObject({
      title: "Sessions — API Reference",
      isHome: false,
      articleSection: "Reference",
      breadcrumbs: [
        { name: "Home", path: "/" },
        { name: "Docs", path: "/docs/" },
        { name: "API Reference", path: "/docs/api/" },
        { name: "Sessions", path: "/docs/api/sessions/" },
      ],
    });
  });

  it("opens hand-written pages on GitHub at their own file and generated ones at their source", async () => {
    const blob = "https://github.com/compozy/compozy/blob/main";
    const cases: [string[], string][] = [
      [["loops", "reference"], `${blob}/packages/site/content/docs/loops/reference-model.mdx`],
      [["api", "sessions"], `${blob}/openapi/compozy.json`],
      [["sdk", "sessions"], `${blob}/packages/site/scripts/generate-sdk-reference.ts`],
    ];
    for (const [slug, githubUrl] of cases) {
      render(await DocsRoutePage(pageProps(slug)));
      expect(mockedPageRender.mastheads.at(-1)?.githubUrl, slug.join("/")).toBe(githubUrl);
    }
  });
});
