import { useLocale } from "@compozy/i18n/react";
import { useRef, useState, type ChangeEvent, type KeyboardEvent } from "react";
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

/** The suggestions, the keyboard and the error of one address field. */
export function useBrowserAddress(options: BrowserAddressOptions, editable: boolean) {
  const { value, onValueChange, sources, searchUrl, onNavigate, onOpenTab, blurOnDone, onEscape } =
    options;
  const locale = useLocale();
  const frame = useRef<HTMLDivElement>(null);
  const [focused, setFocused] = useState(false);
  const [typing, setTyping] = useState(false);
  const [problem, setProblem] = useState<{ text: string; reason: AddressProblem }>();
  const [selected, setSelected] = useState("");
  // Command can keep the old option id after the first result changes. Read the mounted nodes.
  const [activeId, setActiveId] = useState<string>();
  const [listId, setListId] = useState<string>();

  const items: AddressSuggestion[] =
    typing && editable ? addressSuggestions(value, sources, searchUrl, locale) : [];
  const active = items.find(item => item.id === selected)?.id ?? items[0]?.id;
  const reason = problem?.text === value ? problem.reason : undefined;
  const failed = Boolean(reason) && focused;
  const listed = items.length > 0;

  function edit(next: string) {
    onValueChange(next);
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
    } else if (item.kind === "server" || item.kind === "visit") {
      open(browserLocation(item.url).href || null, item.owner);
    } else submit();
  }

  function handleKeyDown(event: KeyboardEvent<HTMLInputElement>) {
    if (event.nativeEvent.isComposing) return;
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
      "aria-expanded": listed,
      "aria-controls": listed ? listId : undefined,
      "aria-activedescendant": listed ? activeId : undefined,
      onChange: (event: ChangeEvent<HTMLInputElement>) => edit(event.target.value),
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
