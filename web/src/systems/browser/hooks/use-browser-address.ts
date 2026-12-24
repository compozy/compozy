import { useLocale } from "@compozy/i18n/react";
import { useLayoutEffect, useRef, useState, type ChangeEvent, type KeyboardEvent } from "react";
import {
  addressProblemMessage,
  browserLocation,
  searchAddress,
  type AddressProblem,
} from "../lib/browser-address";
import {
  addressSuggestions,
  readAddress,
  type AddressSources,
  type AddressSuggestion,
} from "../lib/browser-address-suggestions";

export interface BrowserAddressOptions {
  value: string;
  onValueChange: (value: string) => void;
  sources: AddressSources;
  searchUrl?: string;
  /** Receives a complete HTTP or HTTPS address. `owner` is the project of a selected link. */
  onNavigate: (url: string, owner?: string) => void;
  onOpenTab: (id: string) => void;
  /** Gives the focus back to the page after a choice. */
  blurOnDone?: boolean;
  onEscape?: () => void;
}

/** Only a character that the operator adds at the end can bring the rest of a host. */
function addsAtEnd({ nativeEvent, target }: ChangeEvent<HTMLInputElement>) {
  const { inputType, isComposing } = nativeEvent as InputEvent;
  return inputType === "insertText" && !isComposing && target.selectionEnd === target.value.length;
}

/** The suggestions, the keyboard and the error of one address field. */
export function useBrowserAddress(options: BrowserAddressOptions, editable: boolean) {
  const { value, onValueChange, sources, searchUrl, onNavigate, onOpenTab, blurOnDone, onEscape } =
    options;
  const locale = useLocale();
  const frame = useRef<HTMLDivElement>(null);
  const [focused, setFocused] = useState(false);
  const [typing, setTyping] = useState(false);
  const [completing, setCompleting] = useState(false);
  const [problem, setProblem] = useState<{ text: string; reason: AddressProblem }>();
  const [selected, setSelected] = useState("");
  // Command can keep the old option id after the first result changes. Read the mounted nodes.
  const [activeId, setActiveId] = useState<string>();
  const [listId, setListId] = useState<string>();

  const items: AddressSuggestion[] =
    typing && editable ? addressSuggestions(value, sources, searchUrl, locale, completing) : [];
  const activeItem = items.find(item => item.id === selected) ?? items[0];
  const active = activeItem?.id;
  const completion = activeItem?.kind === "host" ? activeItem.completion : "";
  // The rest of the host is in the field as selected text, so the next key replaces it.
  useLayoutEffect(() => {
    if (!completion) return;
    const input = frame.current?.querySelector("input");
    input?.setSelectionRange(value.length, value.length + completion.length);
  }, [value, completion]);
  const reason = problem?.text === value ? problem.reason : undefined;
  const failed = Boolean(reason) && focused;
  const listed = items.length > 0;

  function edit(next: string, complete: boolean) {
    onValueChange(next);
    setCompleting(complete);
    setSelected("");
    setProblem(undefined);
    setTyping(true);
  }

  function finish() {
    if (blurOnDone) frame.current?.querySelector("input")?.blur();
  }

  function open(url: string | null, owner?: string) {
    setTyping(false);
    if (!url) return setProblem({ text: value, reason: "scheme" });
    if (owner) onNavigate(url, owner);
    else onNavigate(url);
    finish();
  }

  function submit() {
    const parsed = readAddress(value, sources.recent);
    if (parsed.kind === "empty") return;
    if (parsed.kind === "invalid") {
      setTyping(false);
      setProblem({ text: value, reason: parsed.problem });
      return;
    }
    open(parsed.kind === "address" ? parsed.href : searchAddress(parsed.text, searchUrl));
  }

  function choose(item: AddressSuggestion) {
    if (item.kind === "tab") {
      setTyping(false);
      onOpenTab(item.tabId);
      finish();
    } else if (item.kind === "search") {
      open(searchAddress(item.title, searchUrl));
    } else if (item.kind === "open") submit();
    else open(browserLocation(item.url).href || null, item.owner);
  }

  function handleKeyDown(event: KeyboardEvent<HTMLInputElement>) {
    // Safari ends the composition before it sends its Enter, which keeps the code 229.
    if (event.nativeEvent.isComposing || event.keyCode === 229) return;
    if (event.key === "Escape") {
      if (listed || failed || onEscape) event.stopPropagation();
      setTyping(false);
      setProblem(undefined);
      onEscape?.();
    } else if (event.key === "Enter" && !listed) {
      event.preventDefault();
      event.stopPropagation();
      submit();
    } else if (event.key === "Home" || event.key === "End") {
      // These keys move the text cursor, not the selected suggestion.
      event.stopPropagation();
    }
  }

  return {
    frame,
    items,
    active,
    listed,
    message: failed && reason ? addressProblemMessage(reason, locale) : undefined,
    choose,
    correct() {
      setProblem(undefined);
      frame.current?.querySelector("input")?.select();
    },
    select: setSelected,
    activeRef(node: HTMLDivElement | null) {
      if (node) setActiveId(node.id);
    },
    listRef(node: HTMLDivElement | null) {
      if (node) setListId(node.id);
    },
    input: {
      value: value + completion,
      "aria-expanded": listed,
      "aria-controls": listed ? listId : undefined,
      "aria-activedescendant": listed ? activeId : undefined,
      onChange: (event: ChangeEvent<HTMLInputElement>) =>
        edit(event.target.value, addsAtEnd(event)),
      onKeyDown: handleKeyDown,
    },
    invalid: Boolean(reason),
    focus() {
      setFocused(true);
    },
    blur() {
      setFocused(false);
      setTyping(false);
    },
  };
}
