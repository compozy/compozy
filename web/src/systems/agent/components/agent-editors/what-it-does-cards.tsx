import { type Locale, locales } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/agent_editors";
import { useLocale } from "@compozy/i18n/react";
/** S6's side column: how the agent sounds, and what it must never do. */
import { Ban, Plus, X } from "@compozy/ui/icons";
import { useState } from "react";

import {
  Button,
  Input,
  InputGroup,
  InputGroupAddon,
  InputGroupButton,
  InputGroupInput,
  Pill,
  PillGroup,
} from "@compozy/ui";

import { agentEditorMark } from "../../lib/agent-editor-mark";
import type { SoulForm, SoulTone } from "../../lib/agent-soul-form";
import type { AgentPayload } from "../../types";
import { AgentMark } from "../agent-mark";
import { EditorCard } from "./rich-controls";

const TONES = (locale: Locale): readonly { value: SoulTone; label: string; sample: string }[] => [
  {
    value: "direct",
    get label() {
      return m.agent_editors_direct({}, { locale });
    },
    get sample() {
      return m.agent_editors_token_migration_is_stuck_ana_can_unblock_it({}, { locale });
    },
  },
  {
    value: "friendly",
    get label() {
      return m.agent_editors_friendly({}, { locale });
    },
    get sample() {
      return m.agent_editors_heads_up_the_token_migration_got_stuck_ana({}, { locale });
    },
  },
  {
    value: "formal",
    get label() {
      return m.agent_editors_formal({}, { locale });
    },
    get sample() {
      return m.agent_editors_the_token_migration_is_currently_blocked_ana_is({}, { locale });
    },
  },
  {
    value: "custom",
    get label() {
      return m.agent_editors_your_own({}, { locale });
    },
    sample: "",
  },
];

const NEVER_IDEAS = [
  m.agent_editors_suggestion_merge,
  m.agent_editors_suggestion_delete,
  m.agent_editors_suggestion_message,
  m.agent_editors_suggestion_spend,
];

/** The first ideas that the list does not hold. A saved item keeps the language it was added in. */
function openIdeas(items: readonly string[], locale: Locale): readonly string[] {
  const held = new Set(items);
  const ideas = NEVER_IDEAS.flatMap(idea => {
    const texts = locales.map(saved => idea({}, { locale: saved }));
    return texts.some(text => held.has(text)) ? [] : [idea({}, { locale })];
  });
  return ideas.slice(0, 3);
}

export function SoundCard({
  agent,
  form,
  disabled,
  onChange,
}: {
  agent: AgentPayload;
  form: SoulForm;
  disabled: boolean;
  onChange: (patch: Partial<SoulForm>) => void;
}) {
  const locale = useLocale();

  const tone = TONES(locale).find(item => item.value === form.tone);
  return (
    <EditorCard className="gap-4">
      <h2 className="text-item-title font-medium text-fg">
        {m.agent_editors_how_it_should_sound({}, { locale })}
      </h2>
      <PillGroup<SoulTone | "">
        aria-label={m.agent_editors_how_it_should_sound({}, { locale })}
        items={TONES(locale).map(({ value, label }) => ({ value, label, disabled }))}
        onChange={value => onChange({ tone: value === "" ? null : value })}
        value={form.tone ?? ""}
      />
      {form.tone === "custom" ? (
        <Input
          aria-label={m.agent_editors_describe_how_it_should_sound({}, { locale })}
          autoFocus
          disabled={disabled}
          onChange={event => onChange({ customTone: event.target.value })}
          placeholder={m.agent_editors_calm_a_little_dry_no_exclamation_marks({}, { locale })}
          value={form.customTone}
        />
      ) : tone ? (
        <div className="flex items-end gap-2">
          <AgentMark {...agentEditorMark(agent)} quietIdle size={28} surfaceClassName="ring-card" />
          <p className="min-w-0 rounded-lg rounded-bl-xxs bg-sunken px-3 py-2 text-small-body leading-relaxed text-fg-2">
            {tone.sample}
          </p>
        </div>
      ) : null}
    </EditorCard>
  );
}

export function NeverCard({
  items,
  disabled,
  onChange,
}: {
  items: readonly string[];
  disabled: boolean;
  onChange: (next: readonly string[]) => void;
}) {
  const locale = useLocale();

  const [text, setText] = useState("");
  const add = (value: string) => {
    const next = value.trim();
    if (next && !items.includes(next)) onChange([...items, next]);
    setText("");
  };
  const ideas = openIdeas(items, locale);
  return (
    <EditorCard className="gap-4">
      <h2 className="text-item-title font-medium text-fg">
        {m.agent_editors_things_it_must_never_do({}, { locale })}
      </h2>
      {items.length > 0 ? (
        <ul className="flex flex-col divide-y divide-line-soft">
          {items.map(item => (
            <li className="flex min-h-9 items-center gap-2 py-1" key={item}>
              <Ban aria-hidden="true" className="size-3.5 shrink-0 text-muted-foreground" />
              <span className="min-w-0 flex-1 text-small-body text-fg">{item}</span>
              {disabled ? null : (
                <Button
                  aria-label={m.agent_editors_remove_item({ item }, { locale })}
                  onClick={() => onChange(items.filter(other => other !== item))}
                  size="icon-xs"
                  type="button"
                  variant="quiet"
                >
                  <X aria-hidden="true" />
                </Button>
              )}
            </li>
          ))}
        </ul>
      ) : null}
      {disabled ? null : (
        <>
          <form
            onSubmit={event => {
              event.preventDefault();
              add(text);
            }}
          >
            <InputGroup>
              <InputGroupInput
                aria-label={m.agent_editors_add_something_it_must_never_do({}, { locale })}
                onChange={event => setText(event.target.value)}
                placeholder={m.agent_editors_add_another({}, { locale })}
                value={text}
              />
              <InputGroupAddon align="inline-end">
                <InputGroupButton
                  aria-label={m.agent_editors_add({}, { locale })}
                  disabled={!text.trim()}
                  size="icon-xs"
                  type="submit"
                >
                  <Plus aria-hidden="true" />
                </InputGroupButton>
              </InputGroupAddon>
            </InputGroup>
          </form>
          {ideas.length > 0 ? (
            <div className="flex flex-wrap gap-1.5">
              {ideas.map(idea => (
                <Pill
                  key={idea}
                  render={<button onClick={() => add(idea)} type="button" />}
                  size="sm"
                >
                  <Plus aria-hidden="true" />
                  {idea}
                </Pill>
              ))}
            </div>
          ) : null}
        </>
      )}
    </EditorCard>
  );
}
