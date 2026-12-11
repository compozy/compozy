import { cn } from "../../../../lib/utils";
import { Pill } from "../../pill";
import { BADGE_PILL_TONE, blockTone } from "../block-utils";
import type { BadgeNode } from "../types";

/** `badge`: a tinted pill. Signal tones add a leading dot so tone never rides on color alone. */
export function BadgeNodeView({
  label,
  tone,
  className,
}: BadgeNode["props"] & { className?: string }) {
  const trimmed = label.trim();
  if (!trimmed) return null;
  const resolved = blockTone(tone);
  const pillTone = BADGE_PILL_TONE[resolved];
  return (
    <Pill
      className={cn("max-w-full rounded-xxs px-1.5 font-medium", className)}
      data-slot="component-block-badge"
      data-tone={resolved}
      form="tint"
      size="xs"
      tone={pillTone}
    >
      {resolved !== "neutral" ? <Pill.Dot size="sm" tone={pillTone} /> : null}
      <span className="truncate">{trimmed}</span>
    </Pill>
  );
}
