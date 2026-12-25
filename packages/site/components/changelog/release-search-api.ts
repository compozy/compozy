/** The trailing slash is the canonical path: without it the site answers with a redirect. */
const SEARCH_PATH = "/api/changelog-search/";

/** The lower-cased notes and change lines of each release, by version. */
export type ReleaseSearchTexts = Record<string, string>;

export async function loadReleaseSearchTexts(): Promise<ReleaseSearchTexts> {
  const response = await fetch(SEARCH_PATH);
  if (!response.ok) throw new Error(`Release search request failed with status ${response.status}`);
  return (await response.json()) as ReleaseSearchTexts;
}
