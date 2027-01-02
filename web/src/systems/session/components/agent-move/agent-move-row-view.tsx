/** The row in the place of the composer: where the agent is, and the one action for it. */
import * as m from "@compozy/i18n/messages/agent_moves";
import { useLocale } from "@compozy/i18n/react";
import { ArrowRight, TriangleAlert } from "@compozy/ui/icons";

import { Alert, Button, Spinner } from "@compozy/ui";

import {
  agentMoveActionLabel,
  type AgentMoveAction,
  type AgentMoveRowView as AgentMoveRowModel,
} from "../../lib/agent-move-copy";

export interface AgentMoveRowViewProps {
  row: AgentMoveRowModel;
  pending?: boolean;
  error?: string | null;
  onAction: (action: AgentMoveAction) => void;
}

function RowMark({ tone }: { tone: AgentMoveRowModel["tone"] }) {
  switch (tone) {
    case "busy":
      return <Spinner className="size-4 shrink-0" />;
    case "attention":
      return (
        <span className="shrink-0 text-warning">
          <TriangleAlert aria-hidden="true" className="size-4" />
        </span>
      );
    default:
      return <ArrowRight aria-hidden="true" className="size-4 shrink-0 text-muted-foreground" />;
  }
}

export function AgentMoveRowView({ row, pending = false, error, onAction }: AgentMoveRowViewProps) {
  const locale = useLocale();
  const { action } = row;
  const asking = pending && action === "retry";
  const label = asking
    ? m.agent_moves_asking_again({}, { locale })
    : action && agentMoveActionLabel(action, locale);
  return (
    <div className="mx-auto w-full max-w-3xl px-3 pt-2 pb-4 sm:px-6 sm:pb-5">
      <Alert
        className="flex flex-wrap items-center gap-x-3 gap-y-2.5 px-4 py-3.5 sm:flex-nowrap"
        data-place={row.place}
        data-testid="agent-move-row"
        role="status"
        variant="neutral"
      >
        <RowMark tone={asking ? "busy" : row.tone} />
        <span className="flex min-w-0 flex-1 flex-col gap-0.5 text-small-body">
          <span className="text-pretty text-fg">{row.title}</span>
          {row.line ? <span className="text-pretty text-muted-foreground">{row.line}</span> : null}
          {error ? (
            <span className="text-pretty text-destructive" role="alert">
              {error}
            </span>
          ) : null}
        </span>
        {action ? (
          <Button
            className="max-sm:ms-auto"
            disabled={pending}
            onClick={() => onAction(action)}
            size="sm"
            type="button"
            variant={action === "show" ? "secondary" : "primary"}
          >
            {label}
          </Button>
        ) : null}
      </Alert>
    </div>
  );
}
