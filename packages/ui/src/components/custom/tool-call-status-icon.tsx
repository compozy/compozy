"use client";
import { useLocale } from "@compozy/i18n/react";

import { toolCallStatusLabel } from "./tool-call-label";
import { Clock3, ShieldOff, XIcon, type LucideIcon } from "../../icons";
import { cn } from "../../lib/utils";
import { Spinner } from "../spinner";
import type { ToolCallStatus } from "./tool-call-row";

type GlyphStatus = Extract<ToolCallStatus, "failed" | "absorbed" | "declined" | "timed_out">;

// Calm-transcript status budget: only a failure that ended the turn (`failed`)
// carries the danger hue, and an absorbed failure is a GREY × (ADR-009).
// A declined call is a neutral shield, because a denial is not an error. A
// timed-out call is the warning clock. Completion is the resting state, not an
// event: success and empty carry no glyph at all — the row's accessible name
// still states them.
const GLYPHS: Record<GlyphStatus, { Icon: LucideIcon; tone: string }> = {
  failed: { Icon: XIcon, tone: "text-destructive" },
  absorbed: { Icon: XIcon, tone: "text-subtle" },
  declined: { Icon: ShieldOff, tone: "text-subtle" },
  timed_out: { Icon: Clock3, tone: "text-warning" },
};

function isGlyphStatus(status: ToolCallStatus): status is GlyphStatus {
  return Object.hasOwn(GLYPHS, status);
}

export interface ToolCallStatusIconProps {
  status: ToolCallStatus;
  /** Hide the glyph from assistive technology when adjacent text states the status. */
  decorative?: boolean;
  className?: string;
}

/**
 * Trailing status glyph for `ToolCallRow`, one visual language across every tool
 * state: `running` spins, a failure is an × — danger when it ended the turn
 * (`failed`), subtle when the turn kept going (`absorbed`) — `declined` is a
 * neutral shield, `timed_out` is a warning clock, and every resting state
 * (`pending`, `stopped`, `success`, `empty`) renders nothing; a stopped call
 * carries its word instead.
 */
export function ToolCallStatusIcon({ status, decorative, className }: ToolCallStatusIconProps) {
  const locale = useLocale();
  const hidden = decorative === true;
  const label = hidden ? undefined : toolCallStatusLabel(status, locale);
  if (status === "running") {
    return (
      <Spinner
        data-slot="tool-call-row-status"
        data-status={status}
        aria-hidden={hidden ? true : undefined}
        aria-label={label}
        className={cn("size-3 shrink-0 text-subtle", className)}
      />
    );
  }
  if (!isGlyphStatus(status)) return null;
  const { Icon, tone } = GLYPHS[status];
  return (
    <Icon
      data-slot="tool-call-row-status"
      data-status={status}
      role={hidden ? undefined : "img"}
      aria-hidden={hidden ? true : undefined}
      aria-label={label}
      className={cn("size-3 shrink-0", tone, className)}
    />
  );
}
