const GITHUB_API_VERSION = "2026-03-10";

/** Headers of a GitHub read, or `null` in production without the site token: it never reads as a guest. */
export function githubReadHeaders(): Record<string, string> | null {
  const token = process.env.COMPOZY_SITE_GITHUB_TOKEN?.trim();
  if (!token && process.env.VERCEL_ENV === "production") return null;
  return {
    Accept: "application/vnd.github+json",
    "X-GitHub-Api-Version": GITHUB_API_VERSION,
    "User-Agent": "compozy-site",
    ...(token ? { Authorization: `Bearer ${token}` } : {}),
  };
}
