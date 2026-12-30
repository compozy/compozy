/**
 * Requests every page of the published sitemap on a deployed site.
 *
 * `next start` does not run the routing layer of the host, so a page can pass CI and still return
 * 404 to readers. Usage: `node packages/site/scripts/check-live-site.mjs [origin]`.
 */
const origin = new URL(process.argv[2] ?? "https://compozy.com").origin;
const concurrency = 16;
const attempts = 3;
const DISCOVERY_AND_FEED_PATHS = [
  "/llms.txt",
  "/llms-full.txt",
  "/pricing.md",
  "/blog/feed.xml",
  "/changelog/feed.xml",
];
const EXTRA_TARGETS = ["", "/pt-BR"].flatMap(prefix =>
  DISCOVERY_AND_FEED_PATHS.map(path => new URL(`${prefix}${path}`, origin))
);

/** Retries only the answers that a second request can change. */
async function request(url, headers = {}) {
  let problem = "";
  for (let attempt = 1; attempt <= attempts; attempt += 1) {
    try {
      const response = await fetch(url, {
        headers: { "user-agent": "site-check", ...headers },
        redirect: "manual",
        signal: AbortSignal.timeout(20_000),
      });
      const body = await response.text();
      if (response.status < 500 && response.status !== 429) return { response, body };
      problem = `status ${response.status}`;
    } catch (error) {
      problem = String(error);
    }
    await new Promise(wake => setTimeout(wake, attempt * 1_000));
  }
  return { problem };
}

function describe({ response, problem }) {
  if (!response) return problem;
  const location = response.headers.get("location");
  return location ? `status ${response.status} to ${location}` : `status ${response.status}`;
}

const sitemap = await request(`${origin}/sitemap.xml`);
const pages = [...(sitemap.body ?? "").matchAll(/<loc>([^<]+)<\/loc>/g)].map(
  match => new URL(new URL(match[1]).pathname, origin)
);
if (pages.length === 0) {
  console.error(`The sitemap of ${origin} lists no pages (${describe(sitemap)}).`);
  process.exit(1);
}

const seen = new Set(pages.map(page => page.href));
const extraChecks = EXTRA_TARGETS.flatMap(target =>
  seen.has(target.href) ? [] : [{ url: target.href }]
);
const checks = [
  ...pages.flatMap(page => {
    const open = { url: page.href };
    // The router of the site asks for a section with this request when a link to it comes into view.
    const route = page.pathname.replace(/^\/[a-z]{2}-[A-Z]{2}(?=\/)/, "");
    const isSection = route.split("/").filter(Boolean).length < 2 && !/\.[^/]+$/.test(route);
    return isSection ? [open, { url: `${page.href}?_rsc=`, headers: { rsc: "1" } }] : [open];
  }),
  ...extraChecks,
];
const total = checks.length;
const failures = [];

async function drain() {
  for (let check = checks.pop(); check; check = checks.pop()) {
    const result = await request(check.url, check.headers);
    if (result.response?.status !== 200) failures.push(`${check.url} ${describe(result)}`);
  }
}

await Promise.all(Array.from({ length: concurrency }, drain));

if (failures.length > 0) {
  console.error(`${failures.length} of ${total} requests failed:`);
  console.error(failures.toSorted().join("\n"));
  process.exit(1);
}
console.log(
  `${total} requests for ${pages.length} sitemap pages and ${extraChecks.length} discovery/feed targets of ${origin} returned 200.`
);
