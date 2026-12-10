/**
 * Session panels · Session head prototype (`swarm-02-session-head`):
 * covers S1 head toggle states (closed, count, attention, open, unhealthy, two panels,
 * narrow overflow) and S13 entries (`/swarm` slash command, `session.panel.toggle`
 * command palette + shortcuts cheatsheet, and parent grant restriction notice).
 */
import { definePrototype, type PrototypeProps } from "@protohq/cli";

import { CALM_SWARM, NORMAL_SWARM, STARTING_SWARM } from "../swarm-shared/fixtures/swarm";
import { SessionHeadScreen, type SessionHeadPreset } from "./session-head-screen";

export const meta = definePrototype({
  title: "Session panels · Session head",
  spec: "swarm",
  surface: "S1, S13",
  route: "/sessions/$id",
  states: [
    { id: "closed", label: "S1 - Session head - toggle closed (no badge)" },
    { id: "closed-count", label: "S1 - Session head - toggle closed with count" },
    { id: "closed-attention", label: "S1 - Session head - toggle closed with count and attention" },
    { id: "open", label: "S1 - Session head - toggle open (brand glyph, no plate)" },
    { id: "unhealthy", label: "S1 - Session head - unhealthy extension (tooltip open)" },
    { id: "two-panels", label: "S1 - Session head - two extension panels in stable order" },
    { id: "narrow", label: "S1 - Session head - narrow head overflow" },
    { id: "slash-command", label: "S13 - Composer - /swarm in slash command list" },
    { id: "command-palette", label: "S13 - Palette and cheatsheet - session.panel.toggle" },
    { id: "grant-notice", label: "S13 - Transcript - parent tool restriction notice" },
  ],
});

const BASE: SessionHeadPreset = {
  swarm: CALM_SWARM,
  mode: "closed",
};

const PRESETS: Record<string, SessionHeadPreset> = {
  closed: BASE,
  "closed-count": { swarm: CALM_SWARM, mode: "closed-count" },
  "closed-attention": { swarm: NORMAL_SWARM, mode: "closed-attention" },
  open: { swarm: NORMAL_SWARM, mode: "open" },
  unhealthy: { swarm: NORMAL_SWARM, mode: "unhealthy" },
  "two-panels": { swarm: NORMAL_SWARM, mode: "two-panels" },
  narrow: { swarm: NORMAL_SWARM, mode: "narrow" },
  "slash-command": { swarm: STARTING_SWARM, mode: "slash-command" },
  "command-palette": { swarm: NORMAL_SWARM, mode: "command-palette" },
  "grant-notice": { swarm: STARTING_SWARM, mode: "grant-notice" },
};

export default function SessionHeadPrototype({ state }: PrototypeProps) {
  return <SessionHeadScreen key={state} preset={PRESETS[state] ?? BASE} />;
}
