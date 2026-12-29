"use client";

import {
  BARE_SYMBOL_GROWTH,
  BODY_FILL,
  EMOJI_SCALE,
  FALLBACK_SYMBOL_COLOR,
  ICON_SCALE,
  agentAvatarHue,
  agentAvatarTones,
  identityColorsFor,
  identityInkOn,
  identitySurfaceFor,
  identitySurfaceRgb,
  type AgentAvatarAppearance,
  type AgentAvatarState,
} from "@compozy/client-core/identity";
import { useLocale } from "@compozy/i18n/react";

import { Blobatar } from "@blobatar/react";
import "blobatar/motion.css";
import { useReducedMotionConfig } from "motion/react";
import type * as React from "react";

// Direct files, not the `agent-looks` entry: that entry draws blobs through this component. The
// drawings of the characters load later, because the app shows this component at start.
import { MOOD_OF_STATE } from "../../agent-looks/contract";
import { LazyCharacterHead } from "../../agent-looks/lazy-character-head";
import { agentAvatarStateLabels } from "../../lib/agent-avatar";
import { AGENT_AVATAR_POSE, staticAgentAvatarUri } from "../../lib/agent-avatar-uri";
import { cn } from "../../lib/utils";
import { useDocumentTheme } from "./hooks/use-document-theme";
import { KindIcon } from "./kind-icon";
import { providerKindIconRegistry } from "./kind-icon-registry";
import { SpriteIcon, type SpriteIconProps } from "./sprite-icon";
import { StatusDot, type StatusDotTone } from "./status-dot";

/** The accompanying signal: `unknown` makes no claim and `needs-you` wears its own mark. */
const DOT: Partial<Record<AgentAvatarState, StatusDotTone>> = {
  working: "success",
  failed: "destructive",
  paused: "faint",
  idle: "faint",
  starting: "faint",
};

const BADGE_MIN_SIZE = 24;
const NEEDS_YOU_MAX_PX = 18;

export interface AgentAvatarProps extends Omit<React.ComponentProps<"span">, "children"> {
  appearance: AgentAvatarAppearance;
  /** Accessible name; `scope` and the state join it, so a label always says all three. */
  label: string;
  scope?: string;
  state?: AgentAvatarState;
  /** Provider kind for the corner badge, from 24 px. */
  provider?: string | null;
  /** Rendered size in pixels, 16 to 112. */
  size?: number;
  /** Hides the idle dot: a resting row should stay quiet. */
  quietIdle?: boolean;
  /** Surface the badges cut into, so their outline matches what sits behind them. */
  surfaceClassName?: string;
  /** The Lucide sprite an `icon` appearance reads from. */
  spriteUrl?: SpriteIconProps["spriteUrl"];
}

function GeneratedMark({
  appearance,
  size,
  state,
}: {
  appearance: Extract<AgentAvatarAppearance, { avatar: "generated" }>;
  size: number;
  state: AgentAvatarState;
}) {
  const theme = useDocumentTheme();
  const reduced = useReducedMotionConfig();
  const drawn = Math.round(size * BODY_FILL);
  const animated = state === "working" && !reduced;
  return (
    <span
      aria-hidden="true"
      className="absolute top-1/2 left-1/2 grid -translate-x-1/2 -translate-y-1/2 place-items-center [&>img]:max-w-none"
      style={{ height: drawn, width: drawn }}
    >
      {animated ? (
        <Blobatar
          animate="hover"
          expression={AGENT_AVATAR_POSE[state]}
          hue={appearance.color ? agentAvatarHue(appearance.color) : undefined}
          name={appearance.seed}
          size={drawn}
          traits={{ tone: [...agentAvatarTones(appearance.generation, theme)] }}
        />
      ) : (
        <img
          alt=""
          height={drawn}
          src={staticAgentAvatarUri(appearance, state, theme, drawn)}
          width={drawn}
        />
      )}
    </span>
  );
}

function SymbolMark({
  appearance,
  size,
  spriteUrl,
}: {
  appearance: Extract<AgentAvatarAppearance, { avatar: "icon" | "emoji" }>;
  size: number;
  spriteUrl?: SpriteIconProps["spriteUrl"];
}) {
  const theme = useDocumentTheme();
  const color = appearance.color ?? FALLBACK_SYMBOL_COLOR;
  const surface = identitySurfaceFor(theme);
  const bare = appearance.background === "none";
  // Without its plate the symbol fills more of the box, and its ink is measured against the page.
  const scale =
    (appearance.avatar === "icon" ? ICON_SCALE : EMOJI_SCALE) * (bare ? BARE_SYMBOL_GROWTH : 1);
  const plate = bare ? null : identityColorsFor(color, surface);
  const style = plate
    ? { backgroundColor: plate.bg, color: plate.fg }
    : { color: identityInkOn(color, identitySurfaceRgb(surface)).fg };
  return (
    <span
      className="grid size-full place-items-center rounded-[28%]"
      data-background={bare ? "none" : "plate"}
      style={style}
    >
      {appearance.avatar === "icon" ? (
        <SpriteIcon
          name={appearance.icon}
          spriteUrl={spriteUrl ?? ""}
          style={{ height: size * scale, width: size * scale }}
        />
      ) : (
        <span aria-hidden="true" className="leading-none" style={{ fontSize: size * scale }}>
          {appearance.emoji}
        </span>
      )}
    </span>
  );
}

/** The head for the kind of look. A body never shows here: it belongs to the map and the chooser. */
function HeadMark({
  appearance,
  size,
  state,
  spriteUrl,
}: Required<Pick<AgentAvatarProps, "appearance" | "size" | "state">> &
  Pick<AgentAvatarProps, "spriteUrl">) {
  switch (appearance.avatar) {
    case "generated":
      return <GeneratedMark appearance={appearance} size={size} state={state} />;
    case "character":
      return <LazyCharacterHead look={appearance} mood={MOOD_OF_STATE[state]} size={size} />;
    case "icon":
    case "emoji":
      return <SymbolMark appearance={appearance} size={size} spriteUrl={spriteUrl} />;
  }
}

/** A small triangle with soft corners in the Needs you amber, in the signal dot's slot. */
function NeedsYouMark({ size }: { size: number }) {
  const px = Math.min(NEEDS_YOU_MAX_PX, Math.max(8, Math.round(size * 0.3)));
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

/** Pose, provider badge and state signal on one mark. */
function AgentAvatar({
  appearance,
  label,
  scope,
  state = "idle",
  provider = null,
  size = 32,
  quietIdle = false,
  surfaceClassName = "ring-canvas",
  spriteUrl,
  className,
  style,
  ...props
}: AgentAvatarProps) {
  const locale = useLocale();
  const dot = quietIdle && state === "idle" ? undefined : DOT[state];
  const spoken = [label, scope, state === "unknown" ? null : agentAvatarStateLabels(locale)[state]]
    .filter(Boolean)
    .join(", ");
  const badge = Math.max(12, Math.round(size * 0.36));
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
      <HeadMark appearance={appearance} size={size} spriteUrl={spriteUrl} state={state} />
      {state === "needs-you" ? <NeedsYouMark size={size} /> : null}
      {provider && size >= BADGE_MIN_SIZE ? (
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
            style={{ height: badge * 0.66, width: badge * 0.66 }}
          />
        </span>
      ) : null}
      {dot ? (
        <span
          aria-hidden="true"
          className={cn(
            "absolute top-0 right-0 grid place-items-center rounded-full",
            size < BADGE_MIN_SIZE ? "-translate-y-0.5 translate-x-0.5 ring-1" : "ring-2",
            surfaceClassName
          )}
          data-slot="agent-avatar-dot"
        >
          <StatusDot size={size < BADGE_MIN_SIZE ? "sm" : "default"} tone={dot} />
        </span>
      ) : null}
    </span>
  );
}

export { AgentAvatar };
