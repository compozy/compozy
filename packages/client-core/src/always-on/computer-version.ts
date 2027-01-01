/** The first release whose catalog honors `kind=always_on` (#2237). */
const ALWAYS_ON_KIND_SINCE = [0, 8, 6] as const;

/**
 * Whether a computer's catalog can list only its always-on agents. An older daemon ignores an
 * unknown `kind` and would return its whole catalog, so it is never read. A remote computer that
 * reports no version is unknown and is not read; a non-release version (a dev build) is read, and
 * so is a local daemon that reports none.
 */
export function computerReadsAlwaysOnShelf(version: string | undefined, remote = true): boolean {
  const trimmed = version?.trim() ?? "";
  if (trimmed === "") return !remote;
  const match = /^v?(\d+)\.(\d+)\.(\d+)/.exec(trimmed);
  if (!match) return true;
  for (let index = 0; index < ALWAYS_ON_KIND_SINCE.length; index += 1) {
    const part = Number(match[index + 1]);
    if (part !== ALWAYS_ON_KIND_SINCE[index]) return part > ALWAYS_ON_KIND_SINCE[index]!;
  }
  return true;
}
