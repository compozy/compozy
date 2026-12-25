import { useEffect, useRef, useState, type KeyboardEvent, type RefObject } from "react";
import { isImeKey } from "@compozy/ui";

import { mentionSuggestions } from "../lib/panel-mentions";
import type { PanelBlock } from "../types";
import { usePanelComposer } from "./use-panel-composer";
import type { PanelDraftSlot } from "./use-panel-draft";

/** The list scrolls, so it can hold a large team. */
const MAX_NAMES = 60;

const NO_NAMES: readonly string[] = [];

export interface UseTeamComposerInput {
  block: PanelBlock;
  draft: PanelDraftSlot;
  /** Another surface asked to write here, so the field takes the focus. */
  takesFocus: boolean;
  inputRef: RefObject<HTMLTextAreaElement | null>;
  /** The swarm accepted the message. */
  onSent: () => void;
}

/** The text field of the team, with a list of names that the keyboard can walk. */
export function useTeamComposer({
  block,
  draft: slot,
  takesFocus,
  inputRef,
  onSent,
}: UseTeamComposerInput) {
  const composer = usePanelComposer(block, slot);
  const { draft, mentions, disabled } = composer;
  const { typed, suggestions } = mentionSuggestions(draft, mentions, MAX_NAMES);
  const [picked, setPicked] = useState(0);
  /** The draft whose list the operator closed. */
  const [closedAt, setClosedAt] = useState<string | null>(null);
  const complete = suggestions.length === 1 && suggestions[0] === typed;
  const names = disabled || complete || closedAt === draft ? NO_NAMES : suggestions;
  const active = Math.min(picked, names.length - 1);
  const focuses = useRef(takesFocus);

  useEffect(() => {
    const input = inputRef.current;
    if (!input || !focuses.current) return;
    focuses.current = false;
    input.focus({ preventScroll: true });
    input.setSelectionRange(input.value.length, input.value.length);
  }, [inputRef]);

  const setDraft = (next: string) => {
    composer.setDraft(next);
    setPicked(0);
    setClosedAt(null);
  };

  const pick = (name: string) => {
    composer.insertMention(name);
    setPicked(0);
    inputRef.current?.focus({ preventScroll: true });
  };

  const send = async () => {
    if (await composer.send()) onSent();
  };

  const onKeyDown = (event: KeyboardEvent<HTMLTextAreaElement>) => {
    if (isImeKey(event)) return;
    const { key } = event;
    const name = names[active];
    if (name !== undefined) {
      if (key === "ArrowDown" || key === "ArrowUp") {
        event.preventDefault();
        const step = key === "ArrowDown" ? 1 : -1;
        setPicked((active + step + names.length) % names.length);
        return;
      }
      if (key === "Escape") {
        event.preventDefault();
        event.stopPropagation();
        setClosedAt(draft);
        return;
      }
      if ((key === "Enter" && !event.shiftKey && name !== typed) || key === "Tab") {
        event.preventDefault();
        pick(name);
        return;
      }
    }
    if (key !== "Enter" || event.shiftKey) return;
    event.preventDefault();
    void send();
  };

  return {
    draft,
    setDraft,
    notes: composer.notes,
    names,
    active,
    setActive: setPicked,
    canMention: mentions.length > 0,
    canSend: composer.canSend && !disabled && !composer.sending,
    sending: composer.sending,
    disabled,
    pick,
    /** Opens the list of names at the end of the draft. */
    mention: () => {
      if (typed === undefined) {
        setDraft(`${draft}${draft === "" || /\s$/.test(draft) ? "" : " "}@`);
      } else setClosedAt(null);
      inputRef.current?.focus({ preventScroll: true });
    },
    send: () => void send(),
    onKeyDown,
  };
}
