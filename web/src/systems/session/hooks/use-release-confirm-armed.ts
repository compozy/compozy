import { useEffect, useState } from "react";

/** How long Remove worktree stays disabled after a fresh preview replaces a stale one. */
export const RELEASE_REARM_MS = 400;

/**
 * Whether the remove-worktree confirm may act on the stale-refreshed preview `digest`
 * (`_uiux.md` S10). After `409 release_preview_stale` the dialog shows a fresh list, and the
 * confirm stays disabled for a short time so a repeated click cannot remove what the operator
 * has not seen. Pass `null` when no refresh is pending: the confirm is armed at once.
 */
export function useReleaseConfirmArmed(digest: string | null): boolean {
  const [armedDigest, setArmedDigest] = useState<string | null>(null);
  useEffect(() => {
    if (digest === null) return;
    const timer = setTimeout(() => setArmedDigest(digest), RELEASE_REARM_MS);
    return () => clearTimeout(timer);
  }, [digest]);
  return digest === null || armedDigest === digest;
}
