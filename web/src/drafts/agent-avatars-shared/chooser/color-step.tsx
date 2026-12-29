/** The last step of each part: its own color, or one of the identity colors. */
import { cn } from "@compozy/ui";

import type { AgentLook } from "../contract";
import { characterOf } from "../library/characters";
import { SWATCHES, avoids, nameOf, withColor } from "./model";
import { Step } from "./step";

const SWATCH =
  "size-7 rounded-full outline-none transition-transform hover:scale-110 focus-visible:shadow-focus-ring motion-reduce:hover:scale-100 max-sm:size-8";
const ON = "ring-2 ring-fg-strong ring-offset-2 ring-offset-popover";
/** All hues: the drawing has its own color. The colors are data, not a signal. */
const OWN =
  "conic-gradient(from 210deg, #e56aa2, #e8b04a, #4cb782, #2aa8a8, #4ea7fc, #c26ad6, #e56aa2)";

type Swatch = (typeof SWATCHES)[number];
const NONE: readonly Swatch[] = [];

export function ColorStep({
  color,
  onColor,
  unclear = NONE,
  note = null,
}: {
  color: string | undefined;
  /** `undefined` gives the drawing its own color. */
  onColor: (next: string | undefined) => void;
  /** Colors that hide a part of the drawing. */
  unclear?: readonly Swatch[];
  note?: string | null;
}) {
  const name = SWATCHES.find(swatch => swatch.value === color)?.label ?? color;
  return (
    <Step note={note} title="Color" value={name ?? "Its own"}>
      <div aria-label="Color" className="flex flex-wrap items-center gap-2.5 p-0.5" role="group">
        <button
          aria-label="Its own color"
          aria-pressed={color === undefined}
          className={cn(SWATCH, color === undefined && ON)}
          onClick={() => onColor(undefined)}
          style={{ background: OWN }}
          type="button"
        />
        {SWATCHES.map(swatch => (
          <button
            aria-label={swatch.label}
            aria-pressed={swatch.value === color}
            className={cn(
              SWATCH,
              "disabled:opacity-30 disabled:hover:scale-100",
              swatch.value === color && ON
            )}
            disabled={unclear.includes(swatch)}
            key={swatch.value}
            onClick={() => onColor(swatch.value)}
            style={{ backgroundColor: swatch.value }}
            type="button"
          />
        ))}
      </div>
    </Step>
  );
}

export function HeadColorStep({
  look,
  onLook,
}: {
  look: AgentLook;
  onLook: (next: AgentLook) => void;
}) {
  const color = look.avatar === "character" || look.avatar === "generated" ? look.color : undefined;
  const character = look.avatar === "character" ? characterOf(look.character) : undefined;
  const unclear = SWATCHES.filter(swatch => avoids(character, swatch.value));
  return (
    <ColorStep
      color={color}
      note={
        unclear.length > 0
          ? `${nameOf(look)} is not clear in ${unclear.map(one => one.label.toLowerCase()).join(" or ")}`
          : null
      }
      onColor={next => onLook(withColor(look, next))}
      unclear={unclear}
    />
  );
}
