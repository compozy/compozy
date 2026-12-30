import { describe, expect, it, vi } from "vitest";
import { LogoLockup, SymbolGlyph } from "../og/logo";
import { OG_CACHE_CONTROL } from "../og/tokens";

const nextOg = vi.hoisted(() => ({
  ImageResponse: class MockImageResponse {
    readonly element: unknown;
    readonly init: unknown;

    constructor(element: unknown, init: unknown) {
      this.element = element;
      this.init = init;
    }
  },
}));

vi.mock("next/og", () => ({
  ImageResponse: nextOg.ImageResponse,
}));

type ElementLike = {
  type?: unknown;
  props?: {
    children?: unknown;
    style?: Record<string, unknown>;
    fill?: unknown;
    d?: unknown;
  };
};

function isElementLike(value: unknown): value is ElementLike {
  return typeof value === "object" && value !== null && "props" in value;
}

function textContent(value: unknown): string {
  if (typeof value === "string" || typeof value === "number") {
    return String(value);
  }
  if (Array.isArray(value)) {
    return value.map(textContent).join(" ");
  }
  if (isElementLike(value)) {
    return textContent(value.props?.children);
  }
  return "";
}

function styles(value: unknown): Array<Record<string, unknown>> {
  if (Array.isArray(value)) {
    return value.flatMap(styles);
  }
  if (!isElementLike(value)) {
    return [];
  }
  return [value.props?.style, ...styles(value.props?.children)].filter(
    (style): style is Record<string, unknown> => style !== undefined
  );
}

function componentTypes(value: unknown): unknown[] {
  if (Array.isArray(value)) {
    return value.flatMap(componentTypes);
  }
  if (!isElementLike(value)) {
    return [];
  }
  const own = value.type !== undefined ? [value.type] : [];
  return [...own, ...componentTypes(value.props?.children)];
}

function styleStrings(value: unknown): string[] {
  return styles(value).flatMap(style =>
    Object.values(style).filter((v): v is string => typeof v === "string")
  );
}

type MockedImageResponse = InstanceType<typeof nextOg.ImageResponse>;

function asMockImageResponse(value: unknown): MockedImageResponse {
  expect(value).toBeInstanceOf(nextOg.ImageResponse);
  return value as MockedImageResponse;
}

const BEAM = "linear-gradient(90deg, #1df0d7, #1f87fc)";
const PALETTE_VALUES = ["#0a0a0a", "#ececec", "#989898", "rgba(255, 255, 255, 0.08)", BEAM];
const RETIRED_HEXES = ["#E8572A", "#141312", "#1b1b1b", "#383838"];

describe("Landing OpenGraph image (root)", () => {
  it("publishes a static 1200x630 PNG response with alt metadata, cache headers, and embedded fonts", async () => {
    const {
      alt,
      contentType,
      default: Image,
      dynamic,
      size,
    } = await import("@/app/opengraph-image");
    const response = asMockImageResponse(await Image());

    expect(alt).toBe("CompozyOS: the autonomous control plane for your agents");
    expect(contentType).toBe("image/png");
    expect(dynamic).toBe("force-static");
    expect(size).toEqual({ width: 1200, height: 630 });
    expect(response.init).toMatchObject({
      width: 1200,
      height: 630,
      headers: { "Cache-Control": OG_CACHE_CONTROL },
    });
    expect((response.init as { fonts: unknown[] }).fonts.length).toBeGreaterThan(0);
  });

  it("renders the Portuguese footer and cache headers in the localized landing image", async () => {
    const { GET } = await import("@/app/[locale]/opengraph-image/route");
    const response = asMockImageResponse(
      await GET(new Request("https://compozy.com/pt-BR/opengraph-image"), {
        params: Promise.resolve({ locale: "pt-BR" }),
      })
    );
    expect(response.init).toMatchObject({
      width: 1200,
      height: 630,
      headers: { "Cache-Control": OG_CACHE_CONTROL },
    });
    expect(textContent(response.element)).toContain(
      "SISTEMA OPERACIONAL PARA AGENTES DE IA compozy.com MANTENHA SEUS AGENTES EM EXECUÇÃO"
    );
  });

  it("renders the locked hero pair and footer rail with the ink palette", async () => {
    const { default: Image } = await import("@/app/opengraph-image");
    const response = asMockImageResponse(await Image());
    const copy = textContent(response.element);
    const styleValues = styleStrings(response.element);
    const types = componentTypes(response.element);

    expect(copy).toContain("The autonomous control plane for your agents.");
    expect(copy).toContain(
      "See and steer every Claude Code, Codex, and Cursor session. Always-on agents check in on their own, and you step in only when one needs you."
    );
    expect(copy).toContain("COMPOZYOS");
    expect(copy).not.toMatch(/\bBETA\b/u);
    expect(copy).toContain("OPERATING SYSTEM FOR AI AGENTS");
    expect(copy).toContain("KEEP EVERY AGENT RUNNING");
    expect(copy).not.toContain("CREATE · AUTOMATE · SUPERVISE");
    expect(copy).toContain("compozy.com");

    for (const value of PALETTE_VALUES) {
      expect(
        styleValues.some(style => style.includes(value)),
        value
      ).toBe(true);
    }
    for (const hex of RETIRED_HEXES) {
      expect(styleValues).not.toContain(hex);
    }

    expect(types).toContain(LogoLockup);
    expect(types).toContain(SymbolGlyph);

    expect(styleValues).toContain("Instrument Sans");
    expect(styleValues).toContain("Figtree");
    expect(styleValues).toContain("Geist Mono");
    expect(styleValues).not.toContain("Playfair Display");
    expect(styleValues).not.toContain("JetBrains Mono");
  });
});

describe("Docs OpenGraph template", () => {
  it("renders the Portuguese eyebrow and chip with the supplied technical path", async () => {
    const { renderDocsOG } = await import("@/lib/og/templates/docs");
    const response = asMockImageResponse(
      await renderDocsOG({
        locale: "pt-BR",
        variant: "docs",
        title: "Sessões",
        path: "pt-BR/docs/sessions",
      })
    );
    const copy = textContent(response.element);
    expect(copy).toContain("DOCUMENTAÇÃO DO COMPOZYOS");
    expect(copy).toContain("pt-BR/docs/sessions");
    expect(copy).toContain("DOCUMENTAÇÃO COMPOZYOS");
  });

  it("renders the docs eyebrow, technical path, and Instrument Sans title on the beam palette", async () => {
    const { renderDocsOG } = await import("@/lib/og/templates/docs");
    const response = asMockImageResponse(
      await renderDocsOG({
        variant: "docs",
        title: "Sessions and lifecycle",
        description: "How CompozyOS durably runs ACP-compatible agents end to end.",
        path: "docs/sessions/lifecycle",
      })
    );
    const copy = textContent(response.element);
    const styleValues = styleStrings(response.element);
    const types = componentTypes(response.element);

    expect(copy).toContain("COMPOZYOS DOCS");
    expect(copy).toContain("docs/sessions/lifecycle");
    expect(copy).toContain("Sessions and lifecycle");
    expect(copy).toContain("How CompozyOS durably runs ACP-compatible agents end to end.");
    expect(copy).toContain("DOCS");
    expect(copy).toContain("COMPOZYOS");
    expect(copy).toContain("compozy.com");

    expect(types).toContain(LogoLockup);
    expect(styleValues).toContain(BEAM);
    expect(styleValues).toContain("#0a0a0a");
    expect(styleValues).toContain("Figtree");
    expect(styleValues).toContain("Instrument Sans");
    expect(response.init).toMatchObject({
      width: 1200,
      height: 630,
      headers: { "Cache-Control": OG_CACHE_CONTROL },
    });
  });

  it("scales long docs titles and truncates deep pt-BR paths to prevent header overflow", async () => {
    const { renderDocsOG } = await import("@/lib/og/templates/docs");
    const response = asMockImageResponse(
      await renderDocsOG({
        locale: "pt-BR",
        variant: "docs",
        title: "Divida o trabalho em pull requests com subagentes isolados",
        path: "pt-BR/docs/cli/agent/instance/skill-auto-approve/off",
      })
    );
    const copy = textContent(response.element);
    const styleValues = styleStrings(response.element);

    expect(copy).toContain("pt-BR/.../skill-auto-approve/off");
    expect(copy).not.toContain("pt-BR/docs/cli/agent/instance/skill-auto-approve/off");
    expect(styleValues).toContain("56px");
  });
});

describe("Blog OpenGraph template", () => {
  it("renders the Portuguese blog label and byline without changing the author", async () => {
    const { renderBlogOG } = await import("@/lib/og/templates/blog");
    const response = asMockImageResponse(
      await renderBlogOG({
        locale: "pt-BR",
        title: "Conheça o CompozyOS",
        slug: "introducing-compozyos",
        author: "pnauck",
      })
    );
    const copy = textContent(response.element);
    expect(copy).toContain("BLOG DO COMPOZYOS");
    expect(copy).toContain("POR pnauck");
    expect(copy).toContain("compozy.com/pt-BR/blog/introducing-compozyos");
  });

  it("renders editorial title, formatted date, slug-based footer, and accent rail", async () => {
    const { renderBlogOG } = await import("@/lib/og/templates/blog");
    const response = asMockImageResponse(
      await renderBlogOG({
        title: "Introducing CompozyOS, the local agent operating system",
        description:
          "CompozyOS gives every agent CLI a durable home and a shared protocol to coordinate with peers.",
        slug: "introducing-compozyos",
        date: "2026-04-29",
        author: "pnauck",
      })
    );
    const copy = textContent(response.element);
    const styleValues = styleStrings(response.element);
    const types = componentTypes(response.element);

    expect(copy).toContain("COMPOZYOS BLOG");
    expect(copy).toContain("Introducing CompozyOS, the local agent operating system");
    expect(copy).toContain("APR 29, 2026");
    expect(copy).toContain("compozy.com/blog/introducing-compozyos");
    expect(copy).toContain("BY pnauck");

    expect(types).toContain(LogoLockup);
    expect(styleValues).toContain("Instrument Sans");
    expect(styleValues).toContain(BEAM);
  });

  it("hides date and author bits when not provided", async () => {
    const { renderBlogOG } = await import("@/lib/og/templates/blog");
    const response = asMockImageResponse(
      await renderBlogOG({
        title: "Untitled draft",
        slug: "draft-without-date",
      })
    );
    const copy = textContent(response.element);
    expect(copy).toContain("COMPOZYOS BLOG");
    expect(copy).not.toContain("BY ");
    expect(copy).toContain("compozy.com/blog/draft-without-date");
    expect(response.init).toMatchObject({
      width: 1200,
      height: 630,
      headers: { "Cache-Control": OG_CACHE_CONTROL },
    });
  });

  it("scales down long blog titles so multi-line headlines stay inside 1200x630", async () => {
    const { renderBlogOG } = await import("@/lib/og/templates/blog");
    const medium = asMockImageResponse(
      await renderBlogOG({
        locale: "pt-BR",
        title: "Como evitar ações duplicadas nas novas tentativas de agentes de IA",
        slug: "ai-agent-retries-idempotency",
      })
    );
    const compact = asMockImageResponse(
      await renderBlogOG({
        locale: "en",
        title:
          "How CompozyOS's Graph/Loop Editor and Local Gateway Triggers Beat Cloud-Only Agent Orchestration",
        slug: "graph-loop-editor-local-gateway",
      })
    );

    expect(styleStrings(medium.element)).toContain("56px");
    expect(styleStrings(compact.element)).toContain("46px");
  });
});

describe("Page OpenGraph template", () => {
  it("renders a branded 1200x630 PNG card with cache headers, metadata, and chips", async () => {
    const { renderPageOG } = await import("@/lib/og/templates/page");
    const response = asMockImageResponse(
      await renderPageOG({
        locale: "en",
        eyebrow: "Marketplace",
        title: "Slack",
        description: "Search messages, read threads, and follow team discussions from sessions.",
        path: "/marketplace/slack/",
        meta: "Communication",
        chips: ["Official", "MCP", "Extra ignored chip"],
      })
    );
    const copy = textContent(response.element);
    const styleValues = styleStrings(response.element);
    const types = componentTypes(response.element);

    expect(response.init).toMatchObject({
      width: 1200,
      height: 630,
      headers: { "Cache-Control": OG_CACHE_CONTROL },
    });
    expect((response.init as { fonts: unknown[] }).fonts.length).toBeGreaterThan(0);

    expect(copy).toContain("Marketplace");
    expect(copy).toContain("Communication");
    expect(copy).toContain("Slack");
    expect(copy).toContain("Search messages, read threads");
    expect(copy).toContain("compozy.com/marketplace/slack/");
    expect(copy).toContain("Official");
    expect(copy).toContain("MCP");
    expect(copy).not.toContain("Extra ignored chip");
    expect(copy).toContain("COMPOZYOS");

    expect(types).toContain(LogoLockup);
    expect(styleValues).toContain(BEAM);
    expect(styleValues).toContain("#0a0a0a");
    expect(styleValues).toContain("Instrument Sans");
    expect(styleValues).toContain("Figtree");
    expect(styleValues).toContain("Geist Mono");
    expect(styleValues).toContain("72px");
  });

  it("localizes pt-BR footer URLs and scales down long section titles", async () => {
    const { renderPageOG } = await import("@/lib/og/templates/page");
    const response = asMockImageResponse(
      await renderPageOG({
        locale: "pt-BR",
        eyebrow: "Integrações",
        title: "Execute o Claude Code, o Codex e o Cursor no centro de controle autônomo",
        path: "/integrations/",
      })
    );
    const copy = textContent(response.element);
    const styleValues = styleStrings(response.element);

    expect(copy).toContain("Integrações");
    expect(copy).toContain("compozy.com/pt-BR/integrations/");
    expect(copy).toContain("COMPOZYOS");
    expect(styleValues).toContain("46px");
  });
});
