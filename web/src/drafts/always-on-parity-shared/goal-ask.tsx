/** The Goal that waits for the person, as one held row of the shipped "Needs you" section. */
import { ArrowUpRight, Target } from "@compozy/ui/icons";

import { Button } from "@compozy/ui";

import type { CompanionNeeds } from "@/systems/session/hooks/use-companion-needs";

import { COMPANION_COPY } from "./companion-copy";
import { useDraftCopy } from "./locale";

function GoalAsk() {
  const t = useDraftCopy(COMPANION_COPY);
  return (
    <div className="flex flex-col gap-2 rounded-md bg-card p-3 shadow-card">
      <div className="flex items-center gap-1.5 text-eyebrow text-subtle">
        <Target aria-hidden="true" className="size-3 text-attn" />
        <span>{t.goal}</span>
        <span aria-hidden="true">·</span>
        <span>{t.goalApproval}</span>
      </div>
      <h4 className="text-small-body font-medium text-pretty text-fg-strong">{t.goalObjective}</h4>
      <p className="text-small-body text-pretty text-muted-foreground">{t.goalAsk}</p>
      <div>
        <Button size="xs" type="button" variant="secondary">
          {t.goalOpen}
          <ArrowUpRight aria-hidden="true" />
        </Button>
      </div>
    </div>
  );
}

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
