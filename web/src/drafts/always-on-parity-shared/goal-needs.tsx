/** What the shipped "Needs you" section receives when a Goal waits for the person. */
import type { CompanionNeeds } from "@/systems/session/hooks/use-companion-needs";

import { GoalAsk } from "./goal-ask";

const noop = () => undefined;

/** Only the held row is filled: the section counts it and draws it with this card. */
export const GOAL_NEEDS = {
  held: [{ approval_id: "goal-copy" }],
  suspicious: [],
  heldKinds: [],
  loading: false,
  pendingCount: 1,
  onRetry: noop,
  renderHeld: () => <GoalAsk />,
} as unknown as CompanionNeeds;
