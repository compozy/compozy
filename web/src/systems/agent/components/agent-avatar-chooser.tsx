import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/agent";
import { useLocale } from "@compozy/i18n/react";
import { Dices } from "@compozy/ui/icons";
import { useState } from "react";

import {
  Button,
  PillGroup,
  Popover,
  PopoverContent,
  PopoverTrigger,
  SymbolPicker,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
  cn,
  identitySurfaceFor,
  type AgentAvatarAppearance,
  type SymbolValue,
} from "@compozy/ui";

import {
  PROFILE_EMOJIBASE_URL,
  profileIdentitySwatches,
  PROFILE_SPRITE_URL,
  useProfileIconCatalog,
} from "@/systems/profiles";
import { useThemePreference } from "@/systems/theme";

import { nextAgentAvatarSeed } from "../lib/agent-avatar-seed";
import {
  agentSymbolAppearance,
  agentSymbolBackgroundOf,
  agentSymbolOf,
} from "../lib/agent-symbol-appearance";
import { AgentMark } from "./agent-mark";

const HERO = 112;
const FACE = 92;
const SHUFFLE_PICKS = 6;
const SYMBOL_COLOR = "#2aa8a8";

type Mode = "generated" | "symbol";

const MODE_ITEMS = (locale: Locale) => [
  {
    value: "generated" as const,
    get label() {
      return m.agent_character({}, { locale });
    },
  },
  {
    value: "symbol" as const,
    get label() {
      return m.agent_icon_or_emoji({}, { locale });
    },
  },
];

function seedOf(appearance: AgentAvatarAppearance) {
  return appearance.avatar === "generated" ? appearance.seed : "new-agent";
}

function generated(seed: string, color: string | undefined): AgentAvatarAppearance {
  return { avatar: "generated", seed, generation: 1, ...(color ? { color } : {}) };
}

function CharacterPane({
  appearance,
  name,
  onChange,
}: {
  appearance: AgentAvatarAppearance;
  name: string;
  onChange: (next: AgentAvatarAppearance) => void;
}) {
  const locale = useLocale();

  const seed = seedOf(appearance);
  const { color } = appearance;
  const picks = Array.from({ length: SHUFFLE_PICKS }, (_, index) => `${seed}.${index}`);
  return (
    <div className="flex flex-col gap-4">
      <div className="grid grid-cols-3 gap-2">
        {picks.map(pick => (
          <button
            aria-label={m.agent_pick_this_face_for_value(
              { value: name || m.agent_your_agent({}, { locale }) },
              { locale }
            )}
            className="grid h-20 place-items-center rounded-md bg-sunken outline-none hover:bg-hover focus-visible:shadow-focus-ring"
            key={pick}
            onClick={() => onChange(generated(pick, color))}
            type="button"
          >
            <AgentMark
              appearance={generated(pick, color)}
              label={name || m.agent_new_agent({}, { locale })}
              quietIdle
              size={52}
            />
          </button>
        ))}
      </div>
      <Button
        onClick={() => onChange(generated(nextAgentAvatarSeed(seed), color))}
        size="sm"
        type="button"
        variant="secondary"
      >
        <Dices aria-hidden="true" />
        {m.agent_show_me_more({}, { locale })}
      </Button>
      <fieldset className="flex flex-wrap items-center justify-between gap-1">
        <legend className="sr-only">{m.agent_color({}, { locale })}</legend>
        <Button
          aria-pressed={color === undefined}
          onClick={() => onChange(generated(seed, undefined))}
          size="xs"
          type="button"
          variant={color === undefined ? "secondary" : "ghost"}
        >
          {m.agent_auto({}, { locale })}
        </Button>
        {profileIdentitySwatches(locale).map(swatch => (
          <button
            aria-label={swatch.label}
            aria-pressed={color === swatch.value}
            className={cn(
              "size-5 rounded-full outline-none focus-visible:shadow-focus-ring",
              color === swatch.value && "ring-2 ring-fg ring-offset-2 ring-offset-popover"
            )}
            key={swatch.value}
            onClick={() => onChange(generated(seed, swatch.value))}
            style={{ backgroundColor: swatch.value }}
            type="button"
          />
        ))}
      </fieldset>
    </div>
  );
}

function SymbolPane({
  appearance,
  onChange,
}: {
  appearance: AgentAvatarAppearance;
  onChange: (next: AgentAvatarAppearance) => void;
}) {
  const locale = useLocale();
  const { resolvedTheme } = useThemePreference();
  const catalog = useProfileIconCatalog();
  const color = appearance.color ?? SYMBOL_COLOR;
  const symbol = agentSymbolOf(appearance);
  const background = agentSymbolBackgroundOf(appearance);
  const commit = (next: SymbolValue, nextColor: string, nextBackground = background) =>
    onChange(agentSymbolAppearance(next, nextColor, nextBackground));
  return (
    <SymbolPicker
      color={color}
      emojibaseUrl={PROFILE_EMOJIBASE_URL}
      icons={catalog.icons}
      iconsLoading={catalog.loading}
      background={background}
      onBackgroundChange={next => commit(symbol, color, next)}
      onColorChange={next => commit(symbol, next)}
      onSymbolChange={next => commit(next, color)}
      spriteUrl={PROFILE_SPRITE_URL}
      surface={identitySurfaceFor(resolvedTheme)}
      swatches={profileIdentitySwatches(locale)}
      symbol={symbol}
    />
  );
}

/** The big avatar: click to change it, or press the dice to get a different face right away. */
export function AgentAvatarChooser({
  appearance,
  name,
  onChange,
}: {
  appearance: AgentAvatarAppearance;
  name: string;
  onChange: (next: AgentAvatarAppearance) => void;
}) {
  const locale = useLocale();

  const [mode, setMode] = useState<Mode>(
    appearance.avatar === "generated" ? "generated" : "symbol"
  );
  return (
    <div className="relative shrink-0" style={{ height: HERO, width: HERO }}>
      <Popover>
        <PopoverTrigger
          render={
            <button
              aria-label={m.agent_change_how_your_agent_looks({}, { locale })}
              className="group grid size-full place-items-center rounded-2xl outline-none hover:bg-hover focus-visible:shadow-focus-ring data-popup-open:bg-hover"
              data-testid="agent-create-avatar"
              type="button"
            />
          }
        >
          <AgentMark
            appearance={appearance}
            label={name || m.agent_new_agent({}, { locale })}
            quietIdle
            size={FACE}
          />
        </PopoverTrigger>
        <PopoverContent
          align="start"
          className="flex w-80 max-w-(--available-width) flex-col gap-4 p-3"
        >
          <PillGroup items={MODE_ITEMS(locale)} onChange={setMode} size="md" value={mode} />
          {mode === "generated" ? (
            <CharacterPane appearance={appearance} name={name} onChange={onChange} />
          ) : (
            <SymbolPane appearance={appearance} onChange={onChange} />
          )}
        </PopoverContent>
      </Popover>
      <Tooltip>
        <TooltipTrigger
          render={
            <Button
              aria-label={m.agent_shuffle({}, { locale })}
              className="absolute right-0 bottom-0 rounded-full bg-surface-2 shadow-card hover:bg-selected"
              onClick={() =>
                onChange(generated(nextAgentAvatarSeed(seedOf(appearance)), appearance.color))
              }
              size="icon-sm"
              type="button"
              variant="quiet"
            >
              <Dices aria-hidden="true" />
            </Button>
          }
        />
        <TooltipContent>{m.agent_shuffle({}, { locale })}</TooltipContent>
      </Tooltip>
    </div>
  );
}
