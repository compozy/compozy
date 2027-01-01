/** The action that each state of "Then run" starts with. */
export type ThenRunState = "chosen" | "needs-permission" | "missing" | "empty";

/** The only action of the example that the person has not allowed yet. */
export const BLOCKED = "credit-shipping";

export const THEN_RUN_ACTION: Record<ThenRunState, string> = {
  chosen: "draft-replies",
  "needs-permission": BLOCKED,
  missing: "gone",
  empty: "none",
};
