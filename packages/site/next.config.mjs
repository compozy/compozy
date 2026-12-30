import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { createMDX } from "fumadocs-mdx/next";
import extensionsFeed from "../../catalog/v3/extensions.json" with { type: "json" };

const withMDX = createMDX({ macro: { include: ["**/docs-collection.ts"] } });
const repoRoot = resolve(dirname(fileURLToPath(import.meta.url)), "..", "..");
const publicPages =
  "docs|blog|changelog|marketplace|legal|download|pricing|abuse|integrations|glossary|compare|llms.mdx";
const catalogIcons = extensionsFeed.entries.flatMap(entry =>
  entry.icon?.startsWith("https://") ? [new URL(entry.icon)] : []
);
const imageOrigins = new Set([
  ...catalogIcons.map(icon => icon.origin),
  // Blog authors and release contributors. github.com redirects a profile image to the second host.
  "https://github.com",
  "https://avatars.githubusercontent.com",
]);
const contentSecurityPolicy = [
  "default-src 'self'",
  "base-uri 'self'",
  "object-src 'none'",
  "frame-ancestors 'none'",
  // `next dev` evaluates its modules.
  `script-src 'self' 'unsafe-inline'${process.env.NODE_ENV === "development" ? " 'unsafe-eval'" : ""}`,
  "style-src 'self' 'unsafe-inline'",
  `img-src 'self' data: blob: ${[...imageOrigins].join(" ")}`,
  "media-src 'self' data:",
  "font-src 'self'",
  "connect-src 'self'",
  "form-action 'self'",
].join("; ");

/**
 * The files that `lib/marketplace-bundled.ts` reads when it loads. A server function that imports it
 * needs a tracing rule: without the files, an unknown extension name answers 500 and not 404.
 */
const bundledExtensionFiles = [
  "../../extensions/*/extension.json",
  "../../extensions/forge/github/extension.json",
  "../../extensions/*/agents/*/AGENT.md",
  "../../extensions/*/loops/*/loop.yaml",
  "../../extensions/*/skills/*/SKILL.md",
];

const networksRemoval = "/docs/migration/#networks-bridges-and-sandbox-removal";
const memoryRemoval = "/docs/migration/#memory-removal";
const tasksRemoval = "/docs/migration/#loop-substrate-0-9-0";
const marketplaceRemoval = "/docs/migration/#marketplace-acquisition-hard-cut";

/**
 * Addresses that a release, a README or a search index published before the page moved or left.
 * A page that moves or leaves gets a rule here in the same change. The first match wins, and a
 * `/runtime` address can need a second rule. Vercel writes an empty `:path*` as nothing, so a
 * destination uses `:path+` only.
 */
const publishedMoves = [
  ["/docs/operations/desktop-release/", "/docs/operations/desktop-app/"],
  ["/docs/computers/cloud-service/", "/docs/computers/hosted-service/"],
  ["/docs/install/", "/docs/getting-started/installation/"],
  ["/docs/cli-reference/:path*/", "/docs/cli/"],
  ["/docs/memory/:path*/", memoryRemoval],
  ["/docs/cli/memory/:path*/", memoryRemoval],
  ["/docs/api/memory/", memoryRemoval],
  ["/docs/:feature(network|bridges|sandbox)/:path*/", networksRemoval],
  [
    "/docs/cli/:command(network|bridge|ch|notifications|notification-preset)/:path*/",
    networksRemoval,
  ],
  ["/docs/api/:feature(network|bridges)/", networksRemoval],
  ["/docs/guides/coordinate-agents-over-network/", networksRemoval],
  ["/docs/loops/converse-and-decide/", networksRemoval],
  ["/docs/cli/bundle/:path*/", "/docs/cli/extension/"],
  ["/docs/api/bundles/", "/docs/extensions/"],
  ["/docs/resources/bundles/", "/docs/extensions/"],
  ["/docs/skills/marketplace/", marketplaceRemoval],
  ["/docs/cli/skill/:command(install|search|inspect|remove|update)/", marketplaceRemoval],
  ["/docs/cli/mcp/install/", marketplaceRemoval],
  ["/docs/cli/mcp/authorize/", "/docs/cli/mcp/"],
  ["/docs/cli/loop/:command(kill|stop)/", "/docs/cli/loop/cancel/"],
  ["/docs/cli/loop/node/kill/", "/docs/cli/loop/node/cancel/"],
  ["/docs/cli/window/:command(float|group|zoom)/", "/docs/cli/window/move/"],
  ["/docs/cli/window/resize/", "/docs/cli/layout/resize/"],
  ["/docs/cli/layout/frame-resize/", "/docs/cli/layout/resize/"],
  ["/docs/cli/app/update/", "/docs/cli/update/"],
  ["/docs/cli/extension/preview/", "/docs/cli/extension/"],
  [
    "/docs/examples/:example(software-delivery-loop|orchestrate-tasks-loop)/",
    "/docs/examples/deliver-a-spec/",
  ],
  ["/docs/sdk/tasks/", tasksRemoval],
  ["/docs/sdk/gateway/", "/docs/computers/remote-host/"],
  ["/marketplace/bundled/dev-cycle/", "/marketplace/bundled/spec-cycle/"],
  ["/marketplace/:kind(extensions|skills|mcp|bridges)/:path*/", "/marketplace/"],
  ["/blog/introducing-compozy-the-first-agent-network-protocol/", "/blog/"],
  ["/protocol/:path*/", networksRemoval],
  ["/runtime/api-reference/:path*/", "/docs/api/"],
  // Direct 1-hop mappings for moved/removed legacy `/runtime/` paths (avoiding 2-hop chains via `/docs/`).
  ["/runtime/core/memory/:path*/", memoryRemoval],
  ["/runtime/memory/:path*/", memoryRemoval],
  ["/runtime/cli-reference/memory/:path*/", memoryRemoval],
  ["/runtime/core/:feature(network|bridges|sandbox)/:path*/", networksRemoval],
  ["/runtime/:feature(network|bridges|sandbox)/:path*/", networksRemoval],
  [
    "/runtime/cli-reference/:command(network|bridge|ch|notifications|notification-preset)/:path*/",
    networksRemoval,
  ],
  ["/runtime/cli-reference/bundle/:path*/", "/docs/cli/extension/"],
  [
    "/runtime/cli-reference/skill/:command(install|search|inspect|remove|update)/",
    marketplaceRemoval,
  ],
  ["/runtime/cli-reference/mcp/install/", marketplaceRemoval],
  ["/runtime/cli-reference/mcp/authorize/", "/docs/cli/mcp/"],
  ["/runtime/cli-reference/loop/:command(kill|stop)/", "/docs/cli/loop/cancel/"],
  ["/runtime/cli-reference/loop/node/kill/", "/docs/cli/loop/node/cancel/"],
  ["/runtime/cli-reference/window/:command(float|group|zoom)/", "/docs/cli/window/move/"],
  ["/runtime/cli-reference/window/resize/", "/docs/cli/layout/resize/"],
  ["/runtime/cli-reference/layout/frame-resize/", "/docs/cli/layout/resize/"],
  ["/runtime/cli-reference/app/update/", "/docs/cli/update/"],
  ["/runtime/cli-reference/extension/preview/", "/docs/cli/extension/"],
  ["/runtime/cli-reference/task/:path*/", "/docs/cli/loop/executions/"],
  ["/runtime/cli-reference/scheduler/backlog/", "/docs/cli/loop/executions/"],
  ["/runtime/cli-reference/:command(connect|gateway|device|pair)/:path*/", "/docs/computers/"],
  ["/runtime/core/install/", "/docs/getting-started/installation/"],
  ["/runtime/install/", "/docs/getting-started/installation/"],
  ["/runtime/gateway/webhooks/", "/docs/computers/remote-host/#webhook-ingress"],
  ["/runtime/gateway/:path*/", "/docs/computers/"],
  ["/runtime/autonomy/safe-spawn/", "/docs/sessions/safe-spawn/"],
  ["/runtime/autonomy/:path*/", "/docs/loops/executions/"],
  ["/runtime/guides/coordinate-agents-over-network/", networksRemoval],
  ["/runtime/loops/converse-and-decide/", networksRemoval],
  ["/runtime/resources/bundles/", "/docs/extensions/"],
  ["/runtime/skills/marketplace/", marketplaceRemoval],
  ["/runtime/sdk/tasks/", tasksRemoval],
  ["/runtime/sdk/gateway/", "/docs/computers/remote-host/"],
  ["/runtime/cli-reference/", "/docs/cli/"],
  ["/runtime/cli-reference/:path+/", "/docs/cli/:path+/"],
  ["/runtime/", "/docs/"],
  ["/runtime/core/:path+/", "/docs/:path+/"],
  ["/runtime/:path+/", "/docs/:path+/"],
].map(([source, destination]) => ({ source, destination, permanent: true }));

/** @type {import('next').NextConfig} */
const config = {
  // React Compiler (Next 16 stable): auto-memoization so the react-doctor
  // react-compiler-no-manual-memoization rule holds across web + ui + site.
  reactCompiler: true,
  reactStrictMode: true,
  trailingSlash: true,
  poweredByHeader: false,
  headers() {
    return [
      {
        source: "/(.*)",
        headers: [
          { key: "Content-Security-Policy", value: contentSecurityPolicy },
          // Apex-safe HSTS: hosted-route subdomains manage their own TLS lifecycle.
          { key: "Strict-Transport-Security", value: "max-age=63072000" },
          { key: "Content-Language", value: "en" },
          { key: "Referrer-Policy", value: "strict-origin-when-cross-origin" },
          { key: "X-Content-Type-Options", value: "nosniff" },
          { key: "X-Frame-Options", value: "DENY" },
          {
            key: "Permissions-Policy",
            value: "camera=(), microphone=(), geolocation=(), payment=(), usb=()",
          },
        ],
      },
      {
        source: "/pt-BR/(.*)",
        headers: [{ key: "Content-Language", value: "pt-BR" }],
      },
      {
        source: "/api/(.*)",
        headers: [{ key: "X-Robots-Tag", value: "noindex, nofollow" }],
      },
      {
        source: "/install.sh",
        headers: [{ key: "X-Robots-Tag", value: "noindex" }],
      },
    ];
  },
  // The unprefixed English URLs remain public. Only page and feed requests reach this rewrite.
  rewrites() {
    return {
      beforeFiles: [
        { source: "/", destination: "/en/" },
        // Vercel writes an empty `:path*` as nothing. One rule for both cases would send
        // /changelog/ to /en/changelog//, which no dynamic route matches.
        { source: `/:page(${publicPages})/`, destination: "/en/:page/" },
        { source: `/:page(${publicPages})/:path+/`, destination: "/en/:page/:path+/" },
        { source: "/blog/feed.xml", destination: "/en/blog/feed.xml" },
        // Next.js removes the trailing slash after a dot, so this rule serves feed.xml and v1.2.3.
        { source: "/changelog/:version", destination: "/en/changelog/:version" },
        { source: "/og/:path*", destination: "/en/og/:path*" },
        { source: "/llms.txt", destination: "/en/llms.txt" },
        { source: "/llms-full.txt", destination: "/en/llms-full.txt" },
        { source: "/pricing.md", destination: "/en/pricing.md" },
      ],
    };
  },
  redirects() {
    const redirects = [
      ...publishedMoves,
      {
        source: "/docs/gateway/webhooks/",
        destination: "/docs/computers/remote-host/#webhook-ingress",
        permanent: true,
      },
      {
        source: "/docs/gateway/:path*/",
        destination: "/docs/computers/",
        permanent: true,
      },
      {
        source: "/docs/api/gateway/:path*/",
        destination: "/docs/computers/remote-host/",
        permanent: true,
      },
      ...["connect", "gateway", "device", "pair"].map(command => ({
        source: "/docs/cli/" + command + "/:path*/",
        destination: "/docs/computers/",
        permanent: true,
      })),
      {
        source: "/blog/crewai-alternatives/",
        destination: "/blog/git-repository-briefing-python/",
        permanent: true,
      },
      {
        source: "/blog/langchain-alternatives-production-ai-agents/",
        destination: "/blog/agent-framework-architecture/",
        permanent: true,
      },
      {
        source: "/blog/langgraph-alternatives/",
        destination: "/blog/ai-agent-retries-idempotency/",
        permanent: true,
      },
      {
        source: "/blog/what-is-an-os-for-ai-agents/",
        destination: "/blog/defining-agent-sessions-compozyos/",
        permanent: true,
      },
      {
        source: "/blog/orca-vs-openhands/",
        destination: "/blog/cursor-vs-claude-code/",
        permanent: true,
      },
      {
        source: "/docs/examples/implement-tasks-loop/",
        destination: "/docs/examples/deliver-a-spec/",
        permanent: true,
      },
      {
        source: "/docs/examples/review-and-fix-loop/",
        destination: "/docs/examples/deliver-a-spec/",
        permanent: true,
      },
      {
        source: "/docs/automation/jobs/",
        destination: "/docs/automation/schedules/",
        permanent: true,
      },
      {
        source: "/docs/automation/triggers/",
        destination: "/docs/automation/events/",
        permanent: true,
      },
      {
        source: "/docs/autonomy/safe-spawn/",
        destination: "/docs/sessions/safe-spawn/",
        permanent: true,
      },
      {
        source: "/docs/autonomy/:path*/",
        destination: "/docs/loops/executions/",
        permanent: true,
      },
      {
        source: "/docs/worktrees/task-isolation/",
        destination: "/docs/worktrees/loop-environments/",
        permanent: true,
      },
      {
        source: "/docs/cli/task/:path*/",
        destination: "/docs/cli/loop/executions/",
        permanent: true,
      },
      {
        source: "/docs/cli/scheduler/backlog/",
        destination: "/docs/cli/loop/executions/",
        permanent: true,
      },
      {
        source: "/docs/api/tasks/:path*/",
        destination: "/docs/migration/#loop-substrate-0-9-0",
        permanent: true,
      },
    ];
    const canonicalRedirects = [
      {
        source: "/",
        has: [{ type: "host", value: "www\\.compozy\\.com" }],
        destination: "https://compozy.com/",
        permanent: true,
      },
      {
        source: "/:path+/",
        has: [{ type: "host", value: "www\\.compozy\\.com" }],
        destination: "https://compozy.com/:path+/",
        permanent: true,
      },
      {
        source: "/:path+",
        has: [{ type: "host", value: "www\\.compozy\\.com" }],
        destination: "https://compozy.com/:path+",
        permanent: true,
      },
      // Redirect explicit `/en/*` requests to canonical unprefixed English URLs without looping
      // against `beforeFiles` rewrites (Next.js runs redirects before rewrites).
      { source: "/en/", destination: "/", permanent: true },
      { source: "/en/:path+/", destination: "/:path+/", permanent: true },
      { source: "/en/:path+", destination: "/:path+", permanent: true },
    ];
    return [
      ...canonicalRedirects,
      ...redirects,
      ...redirects.map(({ source, destination, permanent }) => ({
        source: `/pt-BR${source}`,
        destination: `/pt-BR${destination}`,
        permanent,
      })),
    ];
  },
  turbopack: {
    root: repoRoot,
  },
  outputFileTracingRoot: repoRoot,
  outputFileTracingIncludes: {
    "/*/og/**": ["./lib/og/fonts/*"],
    "/*/opengraph-image/**": ["./lib/og/fonts/*"],
    "/*/marketplace/bundled/*": bundledExtensionFiles,
    "/*/marketplace/[entryId]": ["../../catalog/packages/*/extension.toml"],
    "/sitemap.xml": bundledExtensionFiles,
  },
  images: {
    remotePatterns: catalogIcons,
    formats: ["image/avif", "image/webp"],
    qualities: [75, 90],
  },
};

export default withMDX(config);
