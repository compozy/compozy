import { TerminalApiError } from "@/systems/terminal";

const WORKTREE_SEARCH_KEY = "worktree";

/**
 * The route search of the tab New opens. `new` marks deliberate creation, so
 * the resolver there opens a fresh terminal instead of adopting a windowless
 * running one. `worktree` names where that terminal starts; the retarget to the
 * created terminal drops both.
 */
export function terminalNewTabSearch(
  retargetSearch: Record<string, unknown>,
  worktreeId: string | null
): Record<string, unknown> {
  return {
    ...retargetSearch,
    new: "1",
    ...(worktreeId === null ? {} : { [WORKTREE_SEARCH_KEY]: worktreeId }),
  };
}

/** The worktree a window's next terminal starts in, from its route search; `null` for the root. */
export function terminalCreateWorktree(search: Record<string, unknown> | undefined): string | null {
  const value = search?.[WORKTREE_SEARCH_KEY];
  return typeof value === "string" && value !== "" ? value : null;
}

const WORKTREE_REFUSALS: ReadonlySet<string> = new Set([
  "worktree_not_found",
  "worktree_not_ready",
  "worktree_missing",
]);

/** Whether the daemon refused a create because its worktree has no usable checkout. */
export function isTerminalWorktreeRefusal(error: unknown): boolean {
  return (
    error instanceof TerminalApiError &&
    error.domainCode !== undefined &&
    WORKTREE_REFUSALS.has(error.domainCode)
  );
}
