/** The last step of each part: its own color, or one of the identity colors. */
import type { AgentAvatarAppearance } from "@compozy/client-core/identity";
import * as m from "@compozy/i18n/messages/agent_looks";
import { useLocale } from "@compozy/i18n/react";
import { cn, localeFormatter, type SymbolSwatch } from "@compozy/ui";
import { characterOf } from "@compozy/ui/agent-looks";

import { profileIdentitySwatches } from "@/systems/profiles";

import { avoids, withColor } from "../../lib/agent-look-model";
import { ArrowGroup } from "./arrow-group";
import { tabStop } from "./cell";
import { LookStep } from "./look-step";
import { headName } from "./look-words";

const SWATCH =
  "size-7 rounded-full outline-none transition-transform hover:scale-110 focus-visible:shadow-focus-ring motion-reduce:transition-none motion-reduce:hover:scale-100 max-sm:size-8";
const ON = "ring-2 ring-fg-strong ring-offset-2 ring-offset-popover";
/** All hues: the drawing has its own color. The colors are data, not a signal. */
const OWN =
  "conic-gradient(from 210deg, #e56aa2, #e8b04a, #4cb782, #2aa8a8, #4ea7fc, #c26ad6, #e56aa2)";

const COLORS = localeFormatter(Intl.ListFormat, { type: "disjunction" });
const NONE: readonly SymbolSwatch[] = [];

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
  unclear?: readonly SymbolSwatch[];
  note?: string | null;
}) {
  const locale = useLocale();
  const swatches = profileIdentitySwatches(locale);
  const now = swatches.find(swatch => swatch.value === color?.toLowerCase());
  const title = m.agent_looks_chooser_color({}, { locale });
  const isUnclear = (swatch: SymbolSwatch) => unclear.some(one => one.value === swatch.value);
  return (
    <LookStep
      note={note}
      title={title}
      value={now?.label ?? color ?? m.agent_looks_chooser_color_own({}, { locale })}
    >
      <ArrowGroup aria-label={title} className="flex flex-wrap items-center gap-2.5 p-0.5">
        <button
          aria-label={m.agent_looks_chooser_color_own_name({}, { locale })}
          aria-pressed={color === undefined}
          className={cn(SWATCH, color === undefined && ON)}
          onClick={() => onColor(undefined)}
          style={{ background: OWN }}
          tabIndex={tabStop(now === undefined || isUnclear(now))}
          type="button"
        />
        {swatches.map(swatch => (
          <button
            aria-label={swatch.label}
            aria-pressed={swatch === now}
            className={cn(
              SWATCH,
              "disabled:opacity-30 disabled:hover:scale-100",
              swatch === now && ON
            )}
            disabled={isUnclear(swatch)}
            key={swatch.value}
            onClick={() => onColor(swatch.value)}
            style={{ backgroundColor: swatch.value }}
            tabIndex={tabStop(swatch === now)}
            type="button"
          />
        ))}
      </ArrowGroup>
    </LookStep>
  );
}

export function HeadColorStep({
  look,
  onLook,
}: {
  look: AgentAvatarAppearance;
  onLook: (next: AgentAvatarAppearance) => void;
}) {
  const locale = useLocale();
  const character = look.avatar === "character" ? characterOf(look.character) : undefined;
  const unclear = profileIdentitySwatches(locale).filter(swatch => avoids(character, swatch.value));
  const colors = COLORS(locale).format(unclear.map(one => one.label.toLocaleLowerCase(locale)));
  return (
    <ColorStep
      color={look.color}
      note={
        unclear.length > 0
          ? m.agent_looks_chooser_color_unclear(
              { name: headName(look, locale), colors },
              { locale }
            )
          : null
      }
      onColor={color => onLook(withColor(look, color))}
      unclear={unclear}
    />
  );
}
