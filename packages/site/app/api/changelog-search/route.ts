import { loadReleasesForStoredCopy } from "@/lib/changelog/stored-releases";
import { searchText, toReleaseView } from "@/lib/changelog/timeline";

/** The complete text that the changelog search reads, by version. The list page asks for it when a reader searches. */
export const revalidate = 300;

export async function GET(): Promise<Response> {
  const releases = await loadReleasesForStoredCopy();
  // A build does not store an error answer, so a search never reads an empty list as the changelog.
  if (!releases) return new Response(null, { status: 503, headers: { "retry-after": "300" } });
  return Response.json(
    Object.fromEntries(
      releases.map(release => [release.version, searchText(toReleaseView(release))])
    )
  );
}
