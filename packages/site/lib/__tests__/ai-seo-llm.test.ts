import { readFileSync } from "node:fs";
import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { NextRequest } from "next/server";
import { describe, expect, it, vi } from "vitest";
import { GET as llmsFullGET } from "@/app/[locale]/llms-full.txt/route";
import {
  generateStaticParams as generateLLMMarkdownStaticParams,
  GET as llmsMarkdownGET,
} from "@/app/[locale]/llms.mdx/[[...slug]]/route";
import { GET as llmsGET } from "@/app/[locale]/llms.txt/route";
import {
  generateStaticParams as generatePricingMarkdownStaticParams,
  GET as pricingMarkdownGET,
} from "@/app/[locale]/pricing.md/route";
import { BUILTIN_PROVIDER_COUNT } from "@/components/landing/provider-data";
import { postBySlug } from "@/lib/blog";
import { localizeMarkdownLinks } from "@/lib/markdown-links";
import type { ChangelogRelease, ChangelogReleasesResult } from "@/lib/changelog/types";
import { expandMdxComponents, hasDynamicReleaseTags } from "@/lib/mdx-llm-expand";
import { buildPricingMarkdown } from "@/lib/pricing-markdown";
import { absoluteUrl, siteConfig } from "@/lib/site-config";

const SITE_ROOT = resolve(dirname(fileURLToPath(import.meta.url)), "..", "..");

type MockDoc = {
  slugs: string[];
  url: string;
  title: string;
  description: string;
  body: string;
};

const mockedPages = vi.hoisted((): MockDoc[] => [
  {
    slugs: ["cli", "session", "list"],
    url: "/docs/cli/session/list",
    title: "compozy session list",
    description: "List sessions in the active workspace.",
    body: "## Usage\n\n```bash\ncompozy session list\n```",
  },
  {
    slugs: ["getting-started", "installation"],
    url: "/docs/getting-started/installation",
    title: "Installation",
    description: "Install CompozyOS desktop app or CLI.",
    body: [
      "Latest stable release (<CurrentReleaseTag />).",
      "",
      '<InstallCommand method="curl-pinned" />',
      "",
      '<InstallCommand method="curl-env" />',
    ].join("\n"),
  },
  {
    slugs: ["cli", "session"],
    url: "/docs/cli/session",
    title: "compozy session",
    description: "Manage durable agent sessions.",
    body: "## Overview\n\nSession commands.",
  },
  {
    slugs: ["migration"],
    url: "/docs/migration",
    title: "Migration guide",
    description: "Breaking-change migration guidance for current CompozyOS releases.",
    body: "## Breaking changes\n\nFollow release steps.",
  },
]);

vi.mock("@/lib/source", () => {
  const buildPages = () =>
    mockedPages.map(page => ({
      slugs: page.slugs,
      url: page.url,
      path: `${page.slugs.join("/")}.mdx`,
      data: {
        title: page.title,
        description: page.description,
        getText: async (mode: string) => (mode === "processed" ? page.body : "RAW"),
        _exports: { rawSource: page.body },
      },
    }));

  const pageTree = {
    name: "Docs",
    children: [
      { type: "separator", name: "Start here" },
      {
        type: "folder",
        name: "Getting started",
        children: [
          { type: "page", name: "Installation", url: "/docs/getting-started/installation" },
        ],
      },
      { type: "page", name: "Migration guide", url: "/docs/migration" },
      { type: "separator", name: "Reference" },
      {
        type: "folder",
        name: "CLI",
        children: [
          { type: "page", name: "compozy session", url: "/docs/cli/session" },
          { type: "page", name: "compozy session list", url: "/docs/cli/session/list" },
        ],
      },
    ],
  };

  const source = {
    pageTree,
    getPages: buildPages,
    generateParams: () => buildPages().map(page => ({ slug: page.slugs })),
    getPage: (slug: string[]) => buildPages().find(page => page.slugs.join("/") === slug.join("/")),
  };
  return { docsSource: source, portugueseSource: source };
});

const sampleRelease = vi.hoisted((): ChangelogRelease => ({
  version: "v0.8.21",
  name: null,
  summary: "Remote Computers and Loop stability.",
  body: "### Features\n\n- Remote Computers improvements.",
  publishedAt: "2026-12-20T12:00:00Z",
  channel: "stable",
  prerelease: false,
  url: "https://github.com/compozy/compozy/releases/tag/v0.8.21",
  assets: [],
  sourceArchiveUrl: "https://example.invalid/tarball",
  sourceZipUrl: "https://example.invalid/zipball",
  headings: [],
  pullRequestNumbers: [],
}));

vi.mock("@/lib/changelog/github-client", () => ({
  loadChangelogReleases: vi.fn(async (): Promise<ChangelogReleasesResult> => ({
    status: "ready",
    releases: [sampleRelease],
  })),
}));

describe("mdx-llm-expand", () => {
  it("returns plain Markdown unchanged without custom MDX tags", () => {
    const plain = "# Plain\n\nJust ordinary Markdown with `inline` code.";
    expect(hasDynamicReleaseTags(plain)).toBe(false);
    expect(expandMdxComponents(plain)).toBe(plain);
  });

  it("expands all custom CompozyOS MDX components into clean Markdown", () => {
    const source = [
      "Release (<CurrentReleaseTag />).",
      "",
      '<InstallCommand method="curl-pinned" />',
      "",
      '<InstallCommand method="curl-env" />',
      "",
      "<PathGrid>",
      '  <PathCard label="Operators" title="Start work" description="Run durable sessions.">',
      '    <PathLink href="/docs/getting-started/installation" icon="Rocket" cta>',
      "      Install the runtime",
      "    </PathLink>",
      "  </PathCard>",
      "</PathGrid>",
      "",
      "<GroupIndex>",
      '  <GroupRow name="Start here">',
      "    Read [Getting started](/docs/getting-started).",
      "  </GroupRow>",
      "</GroupIndex>",
      "",
      "<GuideGrid>",
      '  <GuideCard href="/docs/sessions/orchestration" label="Reference" title="Orchestration" description="Coordinate child sessions." meta="Core" />',
      "</GuideGrid>",
      "",
      "<RouteList>",
      '  <RouteRow href="/docs/operations/daemon" label="Runtime" title="Operations" description="Supervise background work." />',
      "</RouteList>",
      "",
      "<Workflow>",
      '  <WorkflowStep title="Inspect tools">',
      "    Run the command:",
      "",
      "    ```bash",
      "    compozy tool list -o json",
      "    ```",
      "  </WorkflowStep>",
      '  <WorkflowStep title="Invoke tool">',
      "    Call `compozy tool invoke`.",
      "  </WorkflowStep>",
      "</Workflow>",
      "",
      '<Callout type="warning" title="Scope">',
      "  Applies to the current profile.",
      "</Callout>",
      "",
      '<Callout tone="info" eyebrow="Limits">',
      "  Bounded by token budget.",
      "</Callout>",
      "",
      "<OperatorNote>",
      "  Sessions stay local.",
      "</OperatorNote>",
    ].join("\n");

    expect(hasDynamicReleaseTags(source)).toBe(true);
    const expanded = expandMdxComponents(source, { locale: "en", releaseTag: "v0.8.21" });

    expect(expanded).not.toMatch(
      /<\/?(?:CurrentReleaseTag|InstallCommand|PathGrid|PathCard|PathLink|GroupIndex|GroupRow|GuideGrid|GuideCard|RouteList|RouteRow|Workflow|WorkflowStep|Callout|OperatorNote)\b/
    );
    expect(expanded).toContain("Release (`v0.8.21`).");
    expect(expanded).toContain("--version v0.8.21");
    expect(expanded).toContain("COMPOZY_VERSION=v0.8.21");
    expect(expanded).toContain("### Start work (Operators)");
    expect(expanded).toContain("- [Install the runtime](/docs/getting-started/installation)");
    expect(expanded).toContain("- **Start here**: Read [Getting started](/docs/getting-started).");
    expect(expanded).toContain(
      "- [Orchestration](/docs/sessions/orchestration) (Reference · Core): Coordinate child sessions."
    );
    expect(expanded).toContain(
      "- [Operations](/docs/operations/daemon) (Runtime): Supervise background work."
    );
    expect(expanded).toContain("### 1. Inspect tools");
    expect(expanded).toContain("```bash\ncompozy tool list -o json\n```");
    expect(expanded).toContain("### 2. Invoke tool");
    expect(expanded).toContain("> **Scope:** Applies to the current profile.");
    expect(expanded).toContain("> **Limits:** Bounded by token budget.");
    expect(expanded).toContain("> **Note:** Sessions stay local.");
  });

  it("localizes internal card links for pt-BR and preserves JSX inside top-level code fences", () => {
    const source = [
      "```mdx",
      '<Callout title="Literal example">Keep raw inside fence</Callout>',
      "<CurrentReleaseTag />",
      "```",
      "",
      '<GuideCard href="/docs/sessions" label="Guia" title="Sessões" description="Sessões duráveis." />',
    ].join("\n");

    const expanded = expandMdxComponents(source, { locale: "pt-BR", releaseTag: "v0.8.21" });
    expect(expanded).toContain('<Callout title="Literal example">Keep raw inside fence</Callout>');
    expect(expanded).toContain("<CurrentReleaseTag />");
    expect(expanded).toContain("- [Sessões](/pt-BR/docs/sessions) (Guia): Sessões duráveis.");
  });
});

describe("pricing.md route and generator", () => {
  it("generates static params and serves localized Markdown for en and pt-BR", async () => {
    expect(generatePricingMarkdownStaticParams()).toEqual([{ locale: "en" }, { locale: "pt-BR" }]);

    const enResponse = await pricingMarkdownGET(new Request("https://compozy.com/pricing.md"), {
      params: Promise.resolve({ locale: "en" }),
    });
    expect(enResponse.headers.get("Content-Type")).toBe("text/markdown; charset=utf-8");
    expect(enResponse.headers.get("Cache-Control")).toBe("public, max-age=3600, must-revalidate");
    expect(enResponse.headers.get("Link")).toBe('<https://compozy.com/pricing/>; rel="canonical"');

    const enBody = await enResponse.text();
    expect(enBody).toContain("# CompozyOS pricing");
    expect(enBody).toContain("USD 0 forever");
    expect(enBody).toContain("USD 6.67/month, billed yearly");
    expect(enBody).toContain("USD 79.99/year");
    expect(enBody).toContain("USD 9.99/month");
    expect(enBody).toContain("14-day full refund");
    expect(enBody).toContain("| Capability | Free | Pro |");
    expect(enBody).toContain("### What stays free?");
    expect(enBody).toContain("coming soon");

    const ptBody = buildPricingMarkdown("pt-BR");
    expect(ptBody).toContain("# Preços do CompozyOS");
    expect(ptBody).toContain("URL: https://compozy.com/pt-BR/pricing/");
    expect(ptBody).toContain("US$ 0 para sempre");
    expect(ptBody).toContain("US$ 6,67/mês, com cobrança anual");
    expect(ptBody).toContain("US$ 79,99/ano");
    expect(ptBody).toContain("US$ 9,99/mês");
    expect(ptBody).toContain("### O que continua gratuito?");
    expect(ptBody).toContain("em breve");
  });
});

describe("llms.txt, llms-full.txt, and llms.mdx AI-SEO contracts", () => {
  it("publishes llms.txt with key facts, reading order, Optional CLI leaves, and discovery links", async () => {
    const response = await llmsGET(new Request("https://compozy.com/llms.txt"), {
      params: Promise.resolve({ locale: "en" }),
    });
    expect(response.headers.get("Content-Type")).toBe("text/plain; charset=utf-8");
    expect(response.headers.get("Cache-Control")).toBe("public, max-age=3600, must-revalidate");

    const body = await response.text();
    expect(body).toContain("# CompozyOS documentation");
    expect(body).toContain(
      `${BUILTIN_PROVIDER_COUNT} built-in integrations, including Claude Code, Codex, and Cursor`
    );
    expect(body).toContain("[Migration guide](https://compozy.com/llms.mdx/docs/migration/)");
    expect(body).not.toContain("Migrate from CompozyOS v0.2.15 to CompozyOS v0.3");
    expect(body).toContain("https://compozy.com/llms-full.txt");
    expect(body).toContain("https://compozy.com/pricing.md");
    expect(body).toContain("https://compozy.com/pt-BR/llms.txt");
    expect(body).toContain("https://compozy.com/integrations/");
    expect(body).toContain("https://compozy.com/compare/");
    expect(body).toContain("https://compozy.com/glossary/");
    expect(body).toContain("https://compozy.com/blog/");
    expect(body).toContain("https://compozy.com/legal/terms/");
    expect(body).toContain("https://compozy.com/legal/refunds/");
    expect(body).toContain("https://compozy.com/marketplace/bundled/spec-cycle/");
    expect(body).toContain(
      `${siteConfig.repoUrl}/blob/${siteConfig.repoBranch}/openapi/compozy.json`
    );
    expect(body).toContain(
      `${siteConfig.repoUrl}/blob/${siteConfig.repoBranch}/skills/compozy/SKILL.md`
    );

    const referenceIndex = body.indexOf("## Reference");
    const optionalIndex = body.indexOf("## Optional");
    expect(referenceIndex).toBeGreaterThan(0);
    expect(optionalIndex).toBeGreaterThan(referenceIndex);
    expect(body.slice(referenceIndex, optionalIndex)).toContain(
      "[compozy session](https://compozy.com/llms.mdx/docs/cli/session/)"
    );
    expect(body.slice(referenceIndex, optionalIndex)).not.toContain("compozy session list");
    expect(body.slice(optionalIndex)).toContain(
      "[compozy session list](https://compozy.com/llms.mdx/docs/cli/session/list/)"
    );

    const ptResponse = await llmsGET(new Request("https://compozy.com/pt-BR/llms.txt"), {
      params: Promise.resolve({ locale: "pt-BR" }),
    });
    const ptBody = await ptResponse.text();
    expect(ptBody).toContain("# Documentação do CompozyOS");
    expect(ptBody).toContain("https://compozy.com/pt-BR/pricing.md");
    expect(ptBody).toContain("https://compozy.com/pt-BR/integrations/");
    expect(ptBody).toContain("https://compozy.com/llms.txt");
    expect(ptBody).toContain("## Opcional");
  });

  it("front-loads overview, install, pricing, and reading-order docs in llms-full.txt", async () => {
    const response = await llmsFullGET(new Request("https://compozy.com/llms-full.txt"), {
      params: Promise.resolve({ locale: "en" }),
    });
    const body = await response.text();

    const overviewPos = body.indexOf("# CompozyOS\nURL: https://compozy.com/");
    const pricingPos = body.indexOf("## CompozyOS pricing");
    const installPos = body.indexOf(
      "# Installation\nURL: https://compozy.com/docs/getting-started/installation/"
    );
    const cliLeafPos = body.indexOf(
      "# compozy session list\nURL: https://compozy.com/docs/cli/session/list/"
    );
    const releasePos = body.indexOf("# Changelog and release notes v0.8.21");

    expect(overviewPos).toBe(0);
    expect(pricingPos).toBeGreaterThan(overviewPos);
    expect(installPos).toBeGreaterThan(pricingPos);
    expect(cliLeafPos).toBeGreaterThan(installPos);
    expect(releasePos).toBeGreaterThan(cliLeafPos);
    expect(body).toContain("Latest stable release (`v0.8.21`).");
    expect(body).not.toContain("<CurrentReleaseTag");
    expect(body).not.toContain("<InstallCommand");
  });

  it("serves non-CLI pt-BR docs and localized blog post Markdown via llms.mdx", async () => {
    const staticParams = generateLLMMarkdownStaticParams();
    expect(staticParams).toContainEqual({
      locale: "pt-BR",
      slug: ["docs", "getting-started", "installation"],
    });
    expect(staticParams).not.toContainEqual({
      locale: "pt-BR",
      slug: ["docs", "cli", "session", "list"],
    });
    expect(staticParams).toContainEqual({
      locale: "en",
      slug: ["blog", "compozy-0-8-remote-computers"],
    });
    expect(staticParams).toContainEqual({
      locale: "pt-BR",
      slug: ["blog", "compozy-0-8-remote-computers"],
    });

    const enBlog = await llmsMarkdownGET(
      new NextRequest("https://compozy.com/llms.mdx/blog/compozy-0-8-remote-computers/"),
      { params: Promise.resolve({ locale: "en", slug: ["blog", "compozy-0-8-remote-computers"] }) }
    );
    expect(enBlog.headers.get("Content-Type")).toBe("text/markdown; charset=utf-8");
    expect(enBlog.headers.get("Link")).toBe(
      `<${absoluteUrl("/blog/compozy-0-8-remote-computers/")}>; rel="canonical"`
    );
    const enBlogText = await enBlog.text();
    const expectedPost = postBySlug("compozy-0-8-remote-computers", "en");
    expect(expectedPost).toBeDefined();
    expect(enBlogText).toContain(`# ${expectedPost!.title}`);
    expect(enBlogText).toContain("Author: Pedro Nauck");
    expect(enBlogText).not.toContain("---\ntitle:");

    const ptBlog = await llmsMarkdownGET(
      new NextRequest("https://compozy.com/pt-BR/llms.mdx/blog/graph-loop-editor-local-gateway/"),
      {
        params: Promise.resolve({
          locale: "pt-BR",
          slug: ["blog", "graph-loop-editor-local-gateway"],
        }),
      }
    );
    expect(ptBlog.headers.get("Link")).toBe(
      `<${absoluteUrl("/pt-BR/blog/graph-loop-editor-local-gateway/")}>; rel="canonical"`
    );
    const ptBlogText = await ptBlog.text();
    expect(ptBlogText).not.toContain("<Callout");

    await expect(
      llmsMarkdownGET(new NextRequest("https://compozy.com/llms.mdx/blog/missing-post/"), {
        params: Promise.resolve({ locale: "en", slug: ["blog", "missing-post"] }),
      })
    ).rejects.toThrow("NEXT_HTTP_ERROR_FALLBACK;404");
  });

  it("localizes internal public links in Portuguese blog Markdown while preserving assets and code", async () => {
    const ptIntro = await llmsMarkdownGET(
      new NextRequest("https://compozy.com/pt-BR/llms.mdx/blog/introducing-compozyos/"),
      { params: Promise.resolve({ locale: "pt-BR", slug: ["blog", "introducing-compozyos"] }) }
    );
    const ptIntroText = await ptIntro.text();
    expect(ptIntroText).toContain("(/pt-BR/docs/getting-started/installation/)");
    expect(ptIntroText).not.toContain("(/docs/getting-started/installation/)");

    const sample = [
      "Leia o [guia](/docs/sessions/#lifecycle) e [`compozy` CLI](/docs/cli).",
      "Baixe o [script](/blog-examples/repo-briefing/collect-briefing.py) ou veja [Cloud](https://cloud.compozy.com).",
      "Literal inline `[não mudar](/docs/sessions/)` e imagem ![logo](/images/logo.png).",
      "```markdown",
      "[exemplo](/docs/sessions/)",
      "```",
    ].join("\n");
    const localized = localizeMarkdownLinks(sample, "pt-BR");
    expect(localized).toContain("[guia](/pt-BR/docs/sessions/#lifecycle)");
    expect(localized).toContain("[`compozy` CLI](/pt-BR/docs/cli/)");
    expect(localized).toContain("[script](/blog-examples/repo-briefing/collect-briefing.py)");
    expect(localized).toContain("[Cloud](https://cloud.compozy.com)");
    expect(localized).toContain("`[não mudar](/docs/sessions/)`");
    expect(localized).toContain("![logo](/images/logo.png)");
    expect(localized).toContain("```markdown\n[exemplo](/docs/sessions/)\n```");

    const edgeCases = [
      "```markdown",
      "> ```",
      "[example](/docs/cli)",
      "```",
      "",
      "[real](/docs/cli)",
      "",
      "# Literal `",
      "## [Guide](/docs/cli) and `compozy`",
      "",
      "[Escaped bare](/docs/cli#foo\\)bar)",
      "[Escaped angle](</docs/cli#foo\\>bar>)",
      "",
      "[ref]: /docs/sessions",
      "[ref-escaped]: /docs/cli#foo\\)bar",
      "[ref-angle]: </docs/cli#foo\\>bar>",
    ].join("\n");
    const localizedEdges = localizeMarkdownLinks(edgeCases, "pt-BR");
    expect(localizedEdges).toContain("> ```\n[example](/docs/cli)\n```");
    expect(localizedEdges).toContain("[real](/pt-BR/docs/cli/)");
    expect(localizedEdges).toContain("## [Guide](/pt-BR/docs/cli/) and `compozy`");
    expect(localizedEdges).toContain("[Escaped bare](/pt-BR/docs/cli/#foo\\)bar)");
    expect(localizedEdges).toContain("[Escaped angle](</pt-BR/docs/cli/#foo\\>bar>)");
    expect(localizedEdges).toContain("[ref]: /pt-BR/docs/sessions/");
    expect(localizedEdges).toContain("[ref-escaped]: /pt-BR/docs/cli/#foo\\)bar");
    expect(localizedEdges).toContain("[ref-angle]: </pt-BR/docs/cli/#foo\\>bar>");
  });

  it("expands ApiResourceGrid into categorized Markdown resource links in en and pt-BR", async () => {
    const apiPages: MockDoc[] = [
      {
        slugs: ["api"],
        url: "/docs/api",
        title: "API Reference",
        description: "HTTP endpoints.",
        body: "## All API resources\n\n<ApiResourceGrid />",
      },
      {
        slugs: ["api", "sessions"],
        url: "/docs/api/sessions",
        title: "Sessions",
        description: "Sessions HTTP endpoints.",
        body: '<OpenAPIPage document="compozy" operations={[{"path":"/api/sessions","method":"get"},{"path":"/api/sessions","method":"post"}]} />',
      },
    ];
    mockedPages.push(...apiPages);
    try {
      const enResponse = await llmsMarkdownGET(
        new NextRequest("https://compozy.com/llms.mdx/docs/api/"),
        { params: Promise.resolve({ locale: "en", slug: ["docs", "api"] }) }
      );
      const enMarkdown = await enResponse.text();
      expect(enMarkdown).not.toContain("<ApiResourceGrid");
      expect(enMarkdown).toContain("### Workspace");
      expect(enMarkdown).toContain("- [Sessions](/docs/api/sessions/): 2 endpoints");

      const ptResponse = await llmsMarkdownGET(
        new NextRequest("https://compozy.com/pt-BR/llms.mdx/docs/api/"),
        { params: Promise.resolve({ locale: "pt-BR", slug: ["docs", "api"] }) }
      );
      const ptMarkdown = await ptResponse.text();
      expect(ptMarkdown).not.toContain("<ApiResourceGrid");
      expect(ptMarkdown).toContain("### Projeto");
      expect(ptMarkdown).toContain("- [Sessions](/pt-BR/docs/api/sessions/): 2 endpoints");
    } finally {
      mockedPages.splice(-apiPages.length);
    }
  });

  it("localizes inline public-route links in pt-BR docs Markdown while keeping code and external URLs intact", async () => {
    const localizedDoc: MockDoc = {
      slugs: ["guides", "overview"],
      url: "/docs/guides/overview",
      title: "Visão geral dos guias",
      description: "Guias práticos do CompozyOS.",
      body: [
        "Consulte os [Guias](/docs/guides) e a [CLI](/docs/cli#flags).",
        "Veja também [GitHub](https://github.com/compozy/compozy) e literal `[Guias](/docs/guides)`.",
        "",
        '<OperatorNote label="O que o formulário de execução não oferece">',
        "  Não há teto de custo. O custo serve [apenas para",
        "  consulta](/docs/loops/guardrails#cost-is-a-meter-not-a-cap). Para remover o limite,",
        "  defina o [máximo de iterações do",
        "  Loop](/docs/loops/configure#how-it-stores-and-merges) como `0`.",
        "</OperatorNote>",
        "",
        "> ```markdown",
        "> [não localizar](/docs/loops/guardrails)",
        "> ```",
        "",
        "Literal multilinha `[apenas para",
        "consulta](/docs/loops/guardrails)` permanece igual.",
      ].join("\n"),
    };
    mockedPages.push(localizedDoc);
    try {
      const ptResponse = await llmsMarkdownGET(
        new NextRequest("https://compozy.com/pt-BR/llms.mdx/docs/guides/overview/"),
        { params: Promise.resolve({ locale: "pt-BR", slug: ["docs", "guides", "overview"] }) }
      );
      const ptMarkdown = await ptResponse.text();
      expect(ptMarkdown).toContain("[Guias](/pt-BR/docs/guides/)");
      expect(ptMarkdown).toContain("[CLI](/pt-BR/docs/cli/#flags)");
      expect(ptMarkdown).toContain("[GitHub](https://github.com/compozy/compozy)");
      expect(ptMarkdown).toContain("`[Guias](/docs/guides)`");
      expect(ptMarkdown).toContain(
        "[apenas para\n> consulta](/pt-BR/docs/loops/guardrails/#cost-is-a-meter-not-a-cap)"
      );
      expect(ptMarkdown).toContain(
        "[máximo de iterações do\n> Loop](/pt-BR/docs/loops/configure/#how-it-stores-and-merges)"
      );
      expect(ptMarkdown).toContain("> [não localizar](/docs/loops/guardrails)");
      expect(ptMarkdown).toContain("`[apenas para\nconsulta](/docs/loops/guardrails)`");
    } finally {
      mockedPages.pop();
    }
  });

  it("ships a valid /.well-known/ai-catalog.json manifest without retired product naming", () => {
    const raw = readFileSync(resolve(SITE_ROOT, "public/.well-known/ai-catalog.json"), "utf8");
    const parsed = JSON.parse(raw) as {
      name: string;
      url: string;
      resources: Array<{ type: string; url: string }>;
    };

    expect(parsed.name).toBe("CompozyOS");
    expect(parsed.url).toBe("https://compozy.com/");
    const urls = parsed.resources.map(resource => resource.url);
    expect(urls).toContain("https://compozy.com/llms.txt");
    expect(urls).toContain("https://compozy.com/pt-BR/llms.txt");
    expect(urls).toContain("https://compozy.com/llms-full.txt");
    expect(urls).toContain("https://compozy.com/pricing.md");
    expect(urls).toContain("https://compozy.com/.well-known/mcp-client.json");
    expect(raw).not.toMatch(/\bCompozy\b(?! (?:Pro|Cloud|Network)\b|, LLC\b)/);
  });
});
