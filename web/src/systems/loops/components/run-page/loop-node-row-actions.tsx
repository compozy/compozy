import * as m from "@compozy/i18n/messages/loops";
import { useLocale } from "@compozy/i18n/react";
import { Play, Redo2 } from "@compozy/ui/icons";

import { Button } from "@compozy/ui";

import {
  type LoopNodeTimetravelCapability,
  type LoopNodeVerb,
  loopNodeVerbs,
} from "../../lib/loop-node-controls";
import { isOpenWait, type LoopNodeLifecycle } from "../../lib/loop-node-lifecycle";
import { LoopNodeControlMenu } from "./loop-node-control-menu";

interface LoopNodeRowActionsProps {
  node: LoopNodeLifecycle;
  runStatus?: string | null;
  isPending?: boolean;

  timetravel?: LoopNodeTimetravelCapability;
  onVerb: (verb: LoopNodeVerb, node: LoopNodeLifecycle) => void;
}

/**
 * The trailing action cluster on a lifecycle row.
 *
 * A parked lane gets its expected verb as a first-class button — Resume for a
 * paused node, Requeue for a quarantined one — because that is the action the
 * operator came to the row to take. Everything else stays in the `⋯` menu, and
 * the promoted verb is only ever one `loopNodeVerbs` already allows, so this
 * shortcut can never outrun daemon truth.
 */
export function LoopNodeRowActions({
  node,
  runStatus,
  isPending,
  timetravel,
  onVerb,
}: LoopNodeRowActionsProps) {
  const locale = useLocale();

  const verbs = loopNodeVerbs(node, runStatus, timetravel);
  const openWait = node.waits.find(isOpenWait);
  const primary: LoopNodeVerb | null = verbs.includes("resume")
    ? "resume"
    : verbs.includes("requeue")
      ? "requeue"
      : verbs.includes("resume-wait") && openWait?.claimState === "intervention_required"
        ? "resume-wait"
        : null;
  return (
    <span className="flex shrink-0 items-center gap-1.5">
      {primary ? (
        <Button
          data-testid={`loop-node-primary-${primary}-${node.nodeId}`}
          disabled={isPending}
          onClick={() => onVerb(primary, node)}
          size="sm"
          type="button"
          variant="secondary"
        >
          {primary === "requeue" ? <Redo2 aria-hidden="true" /> : <Play aria-hidden="true" />}
          {primary === "resume"
            ? m.loops_resume({}, { locale })
            : primary === "resume-wait"
              ? m.loops_resume_with_data({}, { locale })
              : m.loops_retry({}, { locale })}
        </Button>
      ) : null}
      <LoopNodeControlMenu
        isPending={isPending}
        node={node}
        onVerb={onVerb}
        runStatus={runStatus}
        timetravel={timetravel}
      />
    </span>
  );
}
