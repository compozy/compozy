import { buildPublicSearchIndexes } from "@/lib/public-search-index";
import { createSearchAPI } from "fumadocs-core/search/server";

const english = createSearchAPI("advanced", {
  indexes: () => buildPublicSearchIndexes("en"),
});
let portuguese: typeof english | undefined;

export function GET(request: Request) {
  if (new URL(request.url).searchParams.get("locale") !== "pt-BR") return english.GET(request);
  portuguese ??= createSearchAPI("advanced", {
    language: "portuguese",
    indexes: () => buildPublicSearchIndexes("pt-BR"),
  });
  return portuguese.GET(request);
}
