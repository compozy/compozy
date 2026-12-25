import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/agent";
import { useLocale } from "@compozy/i18n/react";
/** S5: who the agent is, edited where it's shown. The avatar opens its picker, the words edit in place. */
import { Dices, Pencil } from "@compozy/ui/icons";
import { useState, type KeyboardEvent } from "react";

import {
  Button,
  FieldError,
  Input,
  isImeKey,
  PillGroup,
  Popover,
  PopoverContent,
  PopoverTrigger,
  SymbolPicker,
  Textarea,
  cn,
  identitySurfaceFor,
  type AgentAvatarAppearance,
  type AgentAvatarState,
  type SymbolValue,
} from "@compozy/ui";

import {
  PROFILE_EMOJIBASE_URL,
  PROFILE_IDENTITY_SWATCHES,
  profileIdentitySwatches,
  PROFILE_SPRITE_URL,
  useProfileIconCatalog,
} from "@/systems/profiles";
import { useThemePreference } from "@/systems/theme";

import { nextAgentAvatarSeed } from "../../lib/agent-avatar-seed";
import { withAutoAvatarColor } from "../../lib/agent-create-identity";
import {
  agentSymbolAppearance,
  agentSymbolBackgroundOf,
  agentSymbolOf,
} from "../../lib/agent-symbol-appearance";
import { AgentMark } from "../agent-mark";

type AvatarMode = "generated" | "symbol";

const MODE_ITEMS = (locale: Locale) => [
  {
    value: "generated" as const,
    get label() {
      return m.agent_generated({}, { locale });
    },
  },
  {
    value: "symbol" as const,
    get label() {
      return m.agent_icon_or_emoji({}, { locale });
    },
  },
];

const SYMBOL_COLOR = "#2aa8a8";

/**
 * A pending pick shows the color it will save with, so an Auto pick doesn't change color on save.
 * The saved face stays as every other view draws it: a default face keeps its seed-chosen hue.
 */
function previewFace(appearance: AgentAvatarAppearance, pending: boolean) {
  return pending
    ? withAutoAvatarColor(
        appearance,
        PROFILE_IDENTITY_SWATCHES.map(swatch => swatch.value)
      )
    : appearance;
}

interface PaneProps {
  appearance: AgentAvatarAppearance;
  name: string;
  label: string;
  onPick: (next: AgentAvatarAppearance) => void;
}

function generated(seed: string, color: string | undefined): AgentAvatarAppearance {
  return { avatar: "generated", seed, generation: 1, ...(color ? { color } : {}) };
}

function GeneratedPane({
  appearance,
  name,
  label,
  onPick,
  pending,
}: PaneProps & { pending: boolean }) {
  const locale = useLocale();

  const seed = appearance.avatar === "generated" ? appearance.seed : name;
  const { color } = appearance;
  return (
    <div className="flex flex-col gap-3">
      <div className="flex items-center gap-3 rounded-md bg-sunken p-3">
        <AgentMark
          appearance={previewFace(generated(seed, color), pending)}
          label={label}
          quietIdle
          size={48}
          surfaceClassName="ring-sunken"
        />
        <Button
          onClick={() => onPick(generated(nextAgentAvatarSeed(seed), color))}
          size="sm"
          type="button"
          variant="secondary"
        >
          <Dices aria-hidden="true" />
          {m.agent_shuffle({}, { locale })}
        </Button>
      </div>
      <fieldset className="flex flex-wrap items-center gap-1.5">
        <legend className="sr-only">{m.agent_color({}, { locale })}</legend>
        <Button
          aria-pressed={color === undefined}
          onClick={() => onPick(generated(seed, undefined))}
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
            onClick={() => onPick(generated(seed, swatch.value))}
            style={{ backgroundColor: swatch.value }}
            type="button"
          />
        ))}
      </fieldset>
    </div>
  );
}

function SymbolPane({ appearance, onPick }: Pick<PaneProps, "appearance" | "onPick">) {
  const locale = useLocale();
  const { resolvedTheme } = useThemePreference();
  const catalog = useProfileIconCatalog();
  const color = appearance.color ?? SYMBOL_COLOR;
  const symbol = agentSymbolOf(appearance);
  const background = agentSymbolBackgroundOf(appearance);
  const commit = (next: SymbolValue, nextColor: string, nextBackground = background) =>
    onPick(agentSymbolAppearance(next, nextColor, nextBackground));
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

export function AgentAvatarEditor({
  appearance,
  name,
  label,
  provider,
  state,
  size,
  readOnly,
  onSave,
}: {
  appearance: AgentAvatarAppearance;
  name: string;
  label: string;
  provider: string | null;
  state: AgentAvatarState;
  size: number;
  readOnly: boolean;
  onSave: (next: AgentAvatarAppearance) => void;
}) {
  const locale = useLocale();

  const [picked, setPicked] = useState<AgentAvatarAppearance | null>(null);
  const [mode, setMode] = useState<AvatarMode>(
    appearance.avatar === "generated" ? "generated" : "symbol"
  );
  const current = picked ?? appearance;
  const avatar = (
    <AgentMark
      appearance={previewFace(current, picked !== null)}
      label={label}
      provider={provider}
      quietIdle
      size={size}
      state={state}
    />
  );
  if (readOnly) return avatar;
  return (
    <Popover
      onOpenChange={open => {
        if (open || !picked) return;
        onSave(picked);
        setPicked(null);
      }}
    >
      <PopoverTrigger
        aria-label={m.agent_change_picture({}, { locale })}
        className="group/avatar relative shrink-0 rounded-full outline-none focus-visible:shadow-focus-ring"
        data-testid="agent-profile-avatar"
      >
        {avatar}
        <span
          aria-hidden="true"
          className="absolute bottom-0 left-0 grid size-6 place-items-center rounded-full bg-elevated text-muted-foreground opacity-0 pointer-coarse:opacity-100 shadow-card transition-opacity duration-base group-hover/avatar:opacity-100 group-focus-visible/avatar:opacity-100 motion-reduce:transition-none"
        >
          <Pencil className="size-3" />
        </span>
      </PopoverTrigger>
      <PopoverContent align="start" className="flex w-96 max-w-(--available-width) flex-col gap-3">
        <PillGroup items={MODE_ITEMS(locale)} onChange={setMode} size="md" value={mode} />
        {mode === "generated" ? (
          <GeneratedPane
            appearance={current}
            label={label}
            name={name}
            onPick={setPicked}
            pending={picked !== null}
          />
        ) : (
          <SymbolPane appearance={current} onPick={setPicked} />
        )}
      </PopoverContent>
    </Popover>
  );
}

function problemWith(
  text: string,
  label: string,
  max: number,
  required: boolean,
  locale: Locale = getLocale()
) {
  if (required && text.trim() === "") return m.agent_label_cant_be_empty({ label }, { locale });
  if (text.length > max)
    return m.agent_label_can_have_up_to_max_characters({ label, max }, { locale });
  return null;
}

export interface AgentInlineTextProps {
  /** Names the field for screen readers and in its error. */
  label: string;
  value: string;
  max: number;
  required?: boolean;
  multiline?: boolean;
  placeholder?: string;
  readOnly?: boolean;
  /** Type classes, shared by the words and the field so nothing jumps on click. */
  textClassName: string;
  onSave: (next: string) => void;
}

/** Words that turn into a field where they stand: Enter or leaving saves, Esc puts them back. */
export function AgentInlineText({
  label,
  value,
  max,
  required = false,
  multiline = false,
  placeholder,
  readOnly = false,
  textClassName,
  onSave,
}: AgentInlineTextProps) {
  const locale = useLocale();

  const [draft, setDraft] = useState<string | null>(null);
  if (readOnly) return <p className={cn("min-w-0 wrap-anywhere", textClassName)}>{value}</p>;
  if (draft === null) {
    return (
      <button
        aria-label={m.agent_edit_value_value_1(
          { value: String(label.toLowerCase()), value_1: value || "empty" },
          { locale }
        )}
        className={cn(
          "group/edit relative isolate flex max-w-full min-w-0 items-center gap-2 self-start text-start outline-none",
          "before:absolute before:-inset-x-1.5 before:inset-y-0 before:-z-10 before:rounded-sm before:transition-colors before:duration-base hover:before:bg-hover focus-visible:before:shadow-focus-ring motion-reduce:before:transition-none",
          textClassName,
          !value && "text-subtle"
        )}
        onClick={() => setDraft(value)}
        type="button"
      >
        <span className="min-w-0 wrap-anywhere">{value || placeholder}</span>
        <Pencil
          aria-hidden="true"
          className="size-3 shrink-0 text-subtle opacity-0 pointer-coarse:opacity-100 transition-opacity duration-base group-hover/edit:opacity-100 group-focus-visible/edit:opacity-100 motion-reduce:transition-none"
        />
      </button>
    );
  }
  const problem = problemWith(draft, label, max, required, locale);
  const commit = () => {
    if (problem) return;
    const next = draft.trim();
    setDraft(null);
    if (next !== value) onSave(next);
  };
  const onKeyDown = (event: KeyboardEvent<HTMLElement>) => {
    if (isImeKey(event)) return;
    if (event.key === "Escape") setDraft(null);
    if (event.key === "Enter" && !event.shiftKey) {
      event.preventDefault();
      commit();
    }
  };
  const shared = {
    "aria-invalid": problem ? true : undefined,
    "aria-label": label,
    autoFocus: true,
    onBlur: commit,
    onChange: (event: { target: { value: string } }) => setDraft(event.target.value),
    onKeyDown,
    placeholder,
    value: draft,
  };
  return (
    <div className="-mx-1.5 flex min-w-0 flex-col gap-1">
      {multiline ? (
        <Textarea {...shared} className={cn("min-h-0 px-1.5 py-1", textClassName)} rows={2} />
      ) : (
        <Input {...shared} className={cn("h-auto px-1.5 py-0.5", textClassName)} />
      )}
      {problem ? <FieldError>{problem}</FieldError> : null}
    </div>
  );
}
