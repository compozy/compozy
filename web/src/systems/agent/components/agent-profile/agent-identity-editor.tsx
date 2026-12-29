import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/agent";
import * as looks from "@compozy/i18n/messages/agent_looks";
import { useLocale } from "@compozy/i18n/react";
/** S5: who the agent is, edited where it's shown. The avatar opens the look chooser, the words edit in place. */
import { Pencil } from "@compozy/ui/icons";
import { useState, type KeyboardEvent } from "react";

import {
  FieldError,
  Input,
  isImeKey,
  Textarea,
  cn,
  type AgentAvatarAppearance,
  type AgentAvatarState,
} from "@compozy/ui";

import { PROFILE_IDENTITY_SWATCHES } from "@/systems/profiles";

import { drawnLook } from "../../lib/agent-create-identity";
import { sameAppearance, type LooksInUse } from "../../lib/agent-look-model";
import { AgentAvatarChooserDialog } from "../agent-avatar-chooser";
import { AgentMark } from "../agent-mark";

const COLORS = PROFILE_IDENTITY_SWATCHES.map(swatch => swatch.value);

/** The avatar opens the chooser. Closing it saves the look, and only when the look is another one. */
export function AgentAvatarEditor({
  appearance,
  name,
  label,
  provider,
  state,
  size,
  readOnly,
  hasBody = false,
  looksInUse,
  onSave,
}: {
  appearance: AgentAvatarAppearance;
  name: string;
  label: string;
  provider: string | null;
  state: AgentAvatarState;
  size: number;
  readOnly: boolean;
  /** Only an always-on agent has a body. */
  hasBody?: boolean;
  /** The looks of the other agents of the profile. */
  looksInUse?: LooksInUse;
  onSave: (next: AgentAvatarAppearance) => void;
}) {
  const locale = useLocale();
  const [open, setOpen] = useState(false);
  const [picked, setPicked] = useState<AgentAvatarAppearance | null>(null);
  const current = picked ?? appearance;
  const avatar = (
    <AgentMark
      appearance={drawnLook(current, appearance, COLORS)}
      label={label}
      provider={provider}
      quietIdle
      size={size}
      state={state}
    />
  );
  if (readOnly) return avatar;
  const onOpenChange = (next: boolean) => {
    setOpen(next);
    if (next || !picked) return;
    if (!sameAppearance(picked, appearance)) onSave(picked);
    setPicked(null);
  };
  return (
    <>
      <button
        aria-label={looks.agent_looks_chooser_open({}, { locale })}
        className="group/avatar relative shrink-0 cursor-pointer rounded-full outline-none focus-visible:shadow-focus-ring"
        data-testid="agent-profile-avatar"
        onClick={() => onOpenChange(true)}
        type="button"
      >
        {avatar}
        <span
          aria-hidden="true"
          className="absolute bottom-0 left-0 grid size-6 place-items-center rounded-full bg-elevated text-muted-foreground opacity-0 pointer-coarse:opacity-100 shadow-card transition-opacity duration-base group-hover/avatar:opacity-100 group-focus-visible/avatar:opacity-100 motion-reduce:transition-none"
        >
          <Pencil className="size-3" />
        </span>
      </button>
      <AgentAvatarChooserDialog
        alwaysOn={hasBody}
        appearance={current}
        inUse={looksInUse}
        label={label}
        name={name}
        onChange={setPicked}
        onOpenChange={onOpenChange}
        open={open}
      />
    </>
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
