import { useLocale } from "@compozy/i18n/react";
import type { ReactNode } from "react";

import { useSubagentRosterContext } from "@/systems/session/hooks/use-subagent-roster-context";
import { useSubagentRosterSelect } from "@/systems/session/hooks/use-subagent-roster";
import { SubagentCard } from "@/systems/session/components/subagents/subagent-card";
import { SubagentGroup } from "@/systems/session/components/subagents/subagent-group";
import type { SubagentView } from "@/systems/session/components/subagents/types";

import { subagentCardModel } from "./session-timeline-subagents";
import type { SessionSubagentRow } from "./session-timeline.logic";
import {
  useOptionalSessionNavigationTarget,
  useRevealHold,
} from "./hooks/session-navigation-target-context";

export interface SessionSubagentRowViewProps {
  row: SessionSubagentRow;
  /** Renders a provider-native card's inner rows; `null` when it has none. */
  renderNested: (subagentId: string) => ReactNode;
  onGroupOpenChange: () => void;
}

/**
 * A delegation in the parent transcript (S1/S2): one card, or the same-turn
 * group. State comes from the parent's roster by id; the part only names it.
 */
export function SessionSubagentRowView({
  row,
  renderNested,
  onGroupOpenChange,
}: SessionSubagentRowViewProps) {
  const locale = useLocale();

  const { workspaceId, sessionId, onOpen, withComputers } = useSubagentRosterContext();
  const navigation = useOptionalSessionNavigationTarget();
  const revealedId = navigation?.reveal?.subagentId;
  const revealOpen =
    revealedId && !navigation?.released.has(`subagent:${revealedId}`) ? revealedId : undefined;
  const releaseCard = () => {
    if (revealedId) navigation?.releaseDisclosure(`subagent:${revealedId}`);
  };
  const groupHold = useRevealHold(
    row.id,
    reveal => reveal.subagentId !== undefined && row.subagentIds.includes(reveal.subagentId)
  );
  // This row's members only: another card's progress never re-renders it.
  const models = useSubagentRosterSelect(workspaceId, sessionId, roster =>
    row.parts.map(part => {
      const model = subagentCardModel(part, roster, locale);
      return withComputers ? { ...model, subagent: withComputers(model.subagent) } : model;
    })
  );
  const nested = (subagent: SubagentView) => renderNested(subagent.id);
  if (models.length === 1) {
    const [model] = models;
    return (
      <div data-testid="subagent-row" className="flex min-w-0 flex-col">
        <SubagentCard
          subagent={model!.subagent}
          stale={model!.stale}
          onOpen={onOpen}
          nested={nested(model!.subagent)}
          revealOpen={model!.subagent.id === revealOpen}
          onRevealClose={releaseCard}
        />
      </div>
    );
  }
  return (
    <div data-testid="subagent-row" className="flex min-w-0 flex-col">
      <SubagentGroup
        subagents={models.map(model => model.subagent)}
        stale={models.some(model => model.stale)}
        open={row.expanded || groupHold.held}
        onOpenChange={() => {
          if (groupHold.held) {
            groupHold.release();
            if (!row.expanded) return;
          }
          onGroupOpenChange();
        }}
        revealedSubagentId={revealOpen}
        onRevealClose={releaseCard}
        onOpen={onOpen}
        nested={nested}
      />
    </div>
  );
}
