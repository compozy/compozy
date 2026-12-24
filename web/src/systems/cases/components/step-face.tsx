/** An agent shows its avatar. The origin, the result and work without access show a plain icon plate. */
import { agentAvatarAppearance } from "@compozy/client-core/identity";
import { Activity, ClipboardCheck, GitPullRequest, Lock, Radar } from "@compozy/ui/icons";

import { AgentAvatar } from "@compozy/ui";

import { PROFILE_SPRITE_URL } from "@/systems/profiles";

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

export function AgentFace({ name, label, size }: { name: string; label: string; size: number }) {
  return (
    <AgentAvatar
      appearance={agentAvatarAppearance(undefined, name)}
      label={label}
      quietIdle
      size={size}
      spriteUrl={PROFILE_SPRITE_URL}
    />
  );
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
