import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { createMDX } from "fumadocs-mdx/next";
import extensionsFeed from "../../catalog/v3/extensions.json" with { type: "json" };

const withMDX = createMDX({ macro: { include: ["**/docs-collection.ts"] } });
const repoRoot = resolve(dirname(fileURLToPath(import.meta.url)), "..", "..");
const publicPages = "docs|blog|changelog|marketplace|legal|download|pricing|abuse|llms.mdx";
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
          { key: "Referrer-Policy", value: "strict-origin-when-cross-origin" },
          { key: "X-Content-Type-Options", value: "nosniff" },
          { key: "X-Frame-Options", value: "DENY" },
          {
            key: "Permissions-Policy",
            value: "camera=(), microphone=(), geolocation=(), payment=(), usb=()",
          },
        ],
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
      ],
    };
  },
  redirects() {
    const redirects = [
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
    return [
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
    "/api/search": [
      "../../extensions/spec-cycle/extension.json",
      "../../extensions/spec-cycle/agents/*/AGENT.md",
      "../../extensions/spec-cycle/skills/*/SKILL.md",
      "../../extensions/open-design/extension.json",
      "../../extensions/open-design/loops/*/loop.yaml",
      "../../extensions/open-design/agents/*/AGENT.md",
      "../../extensions/open-design/skills/*/SKILL.md",
    ],
  },
  images: {
    remotePatterns: catalogIcons,
    formats: ["image/avif", "image/webp"],
    qualities: [75, 90],
  },
};

export default withMDX(config);
