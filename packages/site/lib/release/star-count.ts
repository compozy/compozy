import { COMPOZY_REPOSITORY } from "../changelog/types";
import { githubReadHeaders } from "./github-request";

/** The stargazers of compozy/compozy, or `null` when GitHub cannot be read. */
export async function readStarCount(): Promise<number | null> {
  const headers = githubReadHeaders();
  if (!headers) return null;
  const { owner, name } = COMPOZY_REPOSITORY;
  try {
    const response = await fetch(`https://api.github.com/repos/${owner}/${name}`, { headers });
    if (!response.ok) {
      console.warn(`Star count unavailable: GitHub answered ${response.status}`);
      return null;
    }
    const { stargazers_count: count } = (await response.json()) as { stargazers_count?: unknown };
    return typeof count === "number" ? count : null;
  } catch (error) {
    console.warn("Star count unavailable: GitHub request failed", error);
    return null;
  }
}
