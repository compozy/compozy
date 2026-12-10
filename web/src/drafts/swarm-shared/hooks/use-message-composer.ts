/**
 * `@` mention autocomplete and send state for the Swarm Messages composer.
 * Ported from AffectUI `collaboration-stream-clean.tsx` composer logic.
 */
import { useRef, useState, type KeyboardEvent } from "react";

export interface ComposerMentionCandidate {
  id: string;
  name: string;
  kind: "member" | "group" | "all";
  subtitle: string;
}

export interface UseMessageComposerOptions {
  candidates: readonly ComposerMentionCandidate[];
  initialDraft?: string;
  defaultMenuOpen?: boolean;
  onSend: (payload: { text: string; recipients: string[]; mentions: string[] }) => void;
}

export function useMessageComposer({
  candidates,
  initialDraft = "",
  defaultMenuOpen = false,
  onSend,
}: UseMessageComposerOptions) {
  const inputRef = useRef<HTMLTextAreaElement>(null);
  const [draft, setDraft] = useState(initialDraft);
  const [mentionQuery, setMentionQuery] = useState<string | null>(defaultMenuOpen ? "" : null);
  const [pickerForced, setPickerForced] = useState(defaultMenuOpen);
  const [activeIndex, setActiveIndex] = useState(0);

  const normalizedQuery = (mentionQuery ?? "").toLowerCase();
  const isOpenIntent = pickerForced || mentionQuery !== null;
  const matching = isOpenIntent
    ? normalizedQuery.length === 0
      ? candidates
      : candidates.filter(
          item =>
            item.name.toLowerCase().includes(normalizedQuery) ||
            item.subtitle.toLowerCase().includes(normalizedQuery)
        )
    : [];
  const memberMatches = matching.filter(item => item.kind === "member");
  const groupMatches = matching.filter(item => item.kind !== "member");
  // When unfiltered ("@"), cap members to 4 so both Members and Groups sections stay visible.
  const memberCandidates =
    normalizedQuery.length === 0 ? memberMatches.slice(0, 4) : memberMatches.slice(0, 6);
  const groupCandidates = groupMatches.slice(0, 4);
  const filteredCandidates = [...memberCandidates, ...groupCandidates];
  const menuOpen = isOpenIntent && filteredCandidates.length > 0;

  const updateDraft = (value: string, selectionStart?: number | null) => {
    setDraft(value);
    const caret = selectionStart ?? value.length;
    const before = value.slice(0, caret);
    const match = /(?:^|\s)@([^\s@]*)$/.exec(before);
    setMentionQuery(match ? (match[1] ?? "") : null);
    if (!match) setPickerForced(false);
    setActiveIndex(0);
  };

  const insertMention = (candidate: ComposerMentionCandidate) => {
    const el = inputRef.current;
    const caret = el?.selectionStart ?? draft.length;
    const before = draft.slice(0, caret);
    const after = draft.slice(caret);
    const replaced =
      mentionQuery !== null
        ? before.replace(/@([^\s@]*)$/, `@${candidate.name} `)
        : `${before}${before && !/\s$/.test(before) ? " " : ""}@${candidate.name} `;
    const next = `${replaced}${after}`;
    setDraft(next);
    setMentionQuery(null);
    setPickerForced(false);
    requestAnimationFrame(() => {
      if (!el) return;
      el.focus();
      el.setSelectionRange(replaced.length, replaced.length);
    });
  };

  const openMentionPicker = () => {
    setPickerForced(prev => !prev);
    setActiveIndex(0);
    inputRef.current?.focus();
  };

  const submit = () => {
    const text = draft.trim();
    if (!text) return;
    const lowered = text.toLowerCase();
    const mentions = candidates.flatMap(item =>
      lowered.includes(`@${item.name.toLowerCase()}`) ? [item.name] : []
    );
    const recipients = mentions.length > 0 ? mentions : ["all"];
    onSend({ text, recipients, mentions });
    setDraft("");
    setMentionQuery(null);
    setPickerForced(false);
  };

  const handleKeyDown = (event: KeyboardEvent<HTMLTextAreaElement>) => {
    if (menuOpen) {
      if (event.key === "ArrowDown") {
        event.preventDefault();
        setActiveIndex(idx => (idx + 1) % filteredCandidates.length);
        return;
      }
      if (event.key === "ArrowUp") {
        event.preventDefault();
        setActiveIndex(idx => (idx - 1 + filteredCandidates.length) % filteredCandidates.length);
        return;
      }
      if (event.key === "Enter" || event.key === "Tab") {
        event.preventDefault();
        const picked = filteredCandidates[activeIndex];
        if (picked) insertMention(picked);
        return;
      }
      if (event.key === "Escape") {
        event.preventDefault();
        setMentionQuery(null);
        setPickerForced(false);
        return;
      }
    }
    if (event.key === "Enter" && !event.shiftKey && !event.nativeEvent.isComposing) {
      event.preventDefault();
      submit();
    }
  };

  return {
    inputRef,
    draft,
    menuOpen,
    filteredCandidates,
    memberCandidates,
    groupCandidates,
    activeIndex,
    setActiveIndex,
    updateDraft,
    insertMention,
    openMentionPicker,
    submit,
    handleKeyDown,
  };
}
