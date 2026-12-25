import { readStarCount } from "@/lib/release/star-count";

/**
 * The star count that the headers show. The site reads GitHub once in ten minutes and answers every
 * visitor from its cache. Thus public traffic cannot spend the quota that the changelog and the
 * downloads share. An answer without a count also stays for that period.
 */
export const revalidate = 600;

export async function GET(): Promise<Response> {
  return Response.json({ stars: await readStarCount() });
}
