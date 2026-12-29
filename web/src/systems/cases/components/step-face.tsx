/** An agent shows its avatar. The origin, the result and work without access show a plain icon plate. */
import { Activity, ClipboardCheck, GitPullRequest, Lock, Radar } from "@compozy/ui/icons";

// Direct files: the agent barrel imports this system.
import { AgentMark } from "@/systems/agent/components/agent-mark";
import { useAgentIdentityView } from "@/systems/agent/hooks/use-agent-identity-view";
import type { AgentIdentityScope } from "@/systems/agent/lib/agent-identity-context";

import { isDeniedStep } from "../lib/selectors";
import type { CaseOutcome, Step } from "../types";

type StepLook = Pick<Step, "kind" | "label" | "agent_name" | "accessible">;

function StepIcon({
  step,
  result,
  className,
}: {
  step: StepLook;
  result?: CaseOutcome | null;
  className: string;
}) {
  if (isDeniedStep(step)) return <Lock className={className} />;
  if (step.kind === "origin") return <Radar className={className} />;
  if (step.kind !== "outcome") return <Activity className={className} />;
  return result?.kind === "pull_request" ? (
    <GitPullRequest className={className} />
  ) : (
    <ClipboardCheck className={className} />
  );
}

/** The face that the agent has in all other places, from the cached catalog. */
export function AgentFace({
  name,
  label,
  size,
  scope,
}: {
  name: string;
  label: string;
  size: number;
  /** The owner of the agent. Without it, the owner that the screen around it gives. */
  scope?: AgentIdentityScope;
}) {
  const { appearance } = useAgentIdentityView(name, scope);
  return <AgentMark appearance={appearance} label={label} quietIdle size={size} />;
}

export function StepFace({
  step,
  size = 28,
  result,
}: {
  step: StepLook;
  /** What a result entry shows. */
  result?: CaseOutcome | null;
  size?: number;
}) {
  if (step.kind === "agent" && !isDeniedStep(step)) {
    return <AgentFace label={step.label} name={step.agent_name ?? step.label} size={size} />;
  }
  return (
    <span
      aria-hidden="true"
      className="grid shrink-0 place-items-center rounded-md bg-surface-2 text-fg-2"
      style={{ height: size, width: size }}
    >
      <StepIcon className={size < 24 ? "size-3" : "size-4"} result={result} step={step} />
    </span>
  );
}
