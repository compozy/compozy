/** The trailing slash is the canonical path: without it the site answers with a redirect. */
const STARS_PATH = "/api/github-stars/";

/** The star count that the site reads from GitHub, or `null` when it has none. */
export async function loadGithubStars(): Promise<number | null> {
  const response = await fetch(STARS_PATH);
  if (!response.ok) throw new Error(`Star count request failed with status ${response.status}`);
  const { stars } = (await response.json()) as { stars?: unknown };
  return typeof stars === "number" ? stars : null;
}
