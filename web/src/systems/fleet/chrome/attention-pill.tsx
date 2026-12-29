/** How many sessions wait for the owner. Each press goes to the next one. */
import { ChevronRight, Hand } from "@compozy/ui/icons";

import { Button } from "@compozy/ui";

export interface AttentionPillProps {
  count: number;
  /** Position of the session on the screen, from 1. Null before the first press. */
  position: number | null;
  onNext: () => void;
}

export function AttentionPill({ count, position, onNext }: AttentionPillProps) {
  if (count === 0) return null;
  const all = count === 1 ? "1 needs you" : `${count} need you`;
  const words = count > 1 && position ? `${position} of ${count}` : all;
  return (
    <Button
      aria-label={`${position ? `${words}. ` : ""}${all}. Go to the next one`}
      className="rounded-pill fv-attn-button tabular-nums shadow-overlay hover:brightness-110"
      data-fv-chrome=""
      data-testid="fleet-attention-pill"
      onClick={onNext}
      size="sm"
      type="button"
    >
      <Hand aria-hidden="true" data-icon="inline-start" />
      {words}
      <ChevronRight aria-hidden="true" data-icon="inline-end" />
    </Button>
  );
}
