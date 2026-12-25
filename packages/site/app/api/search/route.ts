import type { Locale } from "@compozy/i18n";
import { createSearchAPI, type SearchAPI } from "fumadocs-core/search/server";

import { buildPublicSearchIndexes } from "@/lib/public-search-index";

/**
 * The palette shows pages, and Fumadocs counts passages. One passage for each page keeps at least
 * 30 pages in the 60 rows of an answer. Eight passages, the default, can leave only seven.
 */
const search = { limit: 60, groupBy: { properties: ["page_id"], maxResult: 1 } };

/** The index changes only with a deployment, and a deployment clears the CDN. */
const CACHE_CONTROL = "public, max-age=0, s-maxage=86400, stale-while-revalidate=604800";

const apis = new Map<Locale, SearchAPI>();

/** Each server instance builds the index of a language when a reader first needs it. */
function searchApi(locale: Locale): SearchAPI {
  const known = apis.get(locale);
  if (known) return known;
  const api = createSearchAPI("advanced", {
    search,
    language: locale === "pt-BR" ? "portuguese" : undefined,
    indexes: () => buildPublicSearchIndexes(locale),
  });
  apis.set(locale, api);
  return api;
}

export async function GET(request: Request): Promise<Response> {
  const params = new URL(request.url).searchParams;
  const api = searchApi(params.get("locale") === "pt-BR" ? "pt-BR" : "en");
  if (!params.get("query")) {
    // The palette sends this request when it opens. The answer waits for the index, because a host
    // can stop an instance that has no open request, and no cache may answer in its place.
    await api.search("docs");
    return Response.json([], { headers: { "Cache-Control": "no-store" } });
  }
  const response = await api.GET(request);
  if (response.ok) response.headers.set("Cache-Control", CACHE_CONTROL);
  return response;
}
