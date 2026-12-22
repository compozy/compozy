/** The page whose image the operator wants in a message. */
export interface PageImageSource {
  /** The session that owns the Browser. `null` is the workspace Browser. */
  homeSessionId: string | null;
  /** A private tab. Its content exists only in memory. */
  ephemeral: boolean;
  /** The page received a vault value. */
  vaultTainted: boolean;
}

/**
 * The session whose composer receives a page image, or `null` when the action must not show.
 *
 * A session Browser sends the image to its own session. The workspace Browser sends it to the
 * session that shares its desktop tab. `splitSessionIds` lists those sessions, the one that the
 * operator used last first.
 */
export function pageImageTarget(
  page: PageImageSource,
  splitSessionIds: readonly string[]
): string | null {
  if (page.ephemeral || page.vaultTainted) return null;
  return page.homeSessionId ?? splitSessionIds[0] ?? null;
}
