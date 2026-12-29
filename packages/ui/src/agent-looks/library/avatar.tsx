/**
 * The avatar of an agent in lists and panels. A current look goes to `AgentAvatar`. A character
 * gets the same dot, needs-you mark and provider badge.
 */
import type { AgentAvatarState } from "@compozy/client-core/identity";
import { useLocale } from "@compozy/i18n/react";

import { AgentAvatar, type AgentAvatarProps } from "../../components/custom/agent-avatar";
import { KindIcon } from "../../components/custom/kind-icon";
import { providerKindIconRegistry } from "../../components/custom/kind-icon-registry";
import { StatusDot, type StatusDotTone } from "../../components/custom/status-dot";
import { agentAvatarStateLabels } from "../../lib/agent-avatar";
import { cn } from "../../lib/utils";
import { MOOD_OF_STATE, type AgentLook, type CharacterLook } from "../contract";
import { CharacterHead } from "./character-head";

/** These values are the ones of `AgentAvatar`. The product has one component for both. */
const DOT: Partial<Record<AgentAvatarState, StatusDotTone>> = {
  working: "success",
  failed: "destructive",
  paused: "faint",
  idle: "faint",
  starting: "faint",
};
const BADGE_MIN_SIZE = 24;
const BADGE = { least: 12, share: 0.36, icon: 0.66 };
const MARK = { least: 8, most: 18, share: 0.3 };

export interface LookAvatarProps extends Omit<AgentAvatarProps, "appearance"> {
  look: AgentLook;
}

export function LookAvatar({ look, ...props }: LookAvatarProps) {
  if (look.avatar === "character") return <CharacterAvatar look={look} {...props} />;
  return <AgentAvatar {...props} appearance={look} />;
}

function NeedsYouMark({ size }: { size: number }) {
  const px = Math.min(MARK.most, Math.max(MARK.least, Math.round(size * MARK.share)));
  return (
    <svg
      aria-hidden="true"
      className="absolute -top-0.5 -right-0.5 text-attn"
      data-slot="agent-avatar-needs-you"
      height={px}
      viewBox="0 0 12 12"
      width={px}
    >
      <path
        d="M6 2.5 10 9.5H2Z"
        fill="currentColor"
        stroke="currentColor"
        strokeLinejoin="round"
        strokeWidth="3"
      />
    </svg>
  );
}

function CharacterAvatar({
  look,
  label,
  scope,
  state = "idle",
  provider = null,
  size = 32,
  quietIdle = false,
  surfaceClassName = "ring-canvas",
  spriteUrl: _spriteUrl,
  className,
  style,
  ...props
}: Omit<LookAvatarProps, "look"> & { look: CharacterLook }) {
  const locale = useLocale();
  const dot = quietIdle && state === "idle" ? undefined : DOT[state];
  const spoken = [label, scope, state === "unknown" ? null : agentAvatarStateLabels(locale)[state]]
    .filter(Boolean)
    .join(", ");
  const badge = Math.max(BADGE.least, Math.round(size * BADGE.share));
  const tiny = size < BADGE_MIN_SIZE;
  return (
    <span
      {...props}
      aria-label={spoken}
      className={cn("relative inline-grid shrink-0 place-items-center", className)}
      data-slot="agent-avatar"
      data-state={state}
      role="img"
      style={{ ...style, height: size, width: size }}
    >
      <CharacterHead look={look} mood={MOOD_OF_STATE[state]} size={size} />
      {state === "needs-you" ? <NeedsYouMark size={size} /> : null}
      {provider && !tiny ? (
        <span
          aria-hidden="true"
          className={cn(
            "absolute -right-0.5 -bottom-0.5 grid place-items-center rounded-full bg-surface-2 text-fg ring-2",
            surfaceClassName
          )}
          data-slot="agent-avatar-provider"
          style={{ height: badge, width: badge }}
        >
          <KindIcon
            className="size-full"
            kind={provider}
            registry={providerKindIconRegistry}
            style={{ height: badge * BADGE.icon, width: badge * BADGE.icon }}
          />
        </span>
      ) : null}
      {dot ? (
        <span
          aria-hidden="true"
          className={cn(
            "absolute top-0 right-0 grid place-items-center rounded-full",
            tiny ? "-translate-y-0.5 translate-x-0.5 ring-1" : "ring-2",
            surfaceClassName
          )}
          data-slot="agent-avatar-dot"
        >
          <StatusDot size={tiny ? "sm" : "default"} tone={dot} />
        </span>
      ) : null}
    </span>
  );
}
