import { readStarCount } from "@/lib/release/star-count";

export const dynamic = "force-dynamic";

/**
 * The star count that the headers show. GitHub allows 60 anonymous reads an hour for each address,
 * so visitors behind a shared one got no count. The CDN answers them from one read an hour.
 */
export async function GET(): Promise<Response> {
  const stars = await readStarCount();
  const seconds = stars === null ? 60 : 3600;
  return Response.json(
    { stars },
    { headers: { "Cache-Control": `public, s-maxage=${seconds}, stale-while-revalidate=86400` } }
  );
}
