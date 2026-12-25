import { isImeKey, type TerminalSearchResult, type TerminalViewHandle } from "@compozy/ui";
import { useEffect, useRef, useState, type KeyboardEvent, type RefObject } from "react";

type HandleRef = RefObject<TerminalViewHandle | null>;

/** Keep the subscription and its highlights scoped to the open search field. */
export function useTerminalSearchResults(
  handleRef: HandleRef,
  inputRef: RefObject<HTMLInputElement | null>
) {
  const [result, setResult] = useState<TerminalSearchResult | null>(null);
  useEffect(() => {
    inputRef.current?.focus();
    inputRef.current?.select();
    const handle = handleRef.current;
    const unsubscribe = handle?.onSearchResults(setResult);
    return () => {
      unsubscribe?.();
      handle?.clearSearch();
    };
  }, [handleRef, inputRef]);
  return result;
}

function isFindKey(event: KeyboardEvent) {
  return (
    !event.altKey &&
    event.key.toLowerCase() === "f" &&
    ((event.metaKey && !event.ctrlKey && !event.shiftKey) ||
      (event.ctrlKey && event.shiftKey && !event.metaKey))
  );
}

export function useTerminalSearch(handleRef: HandleRef) {
  const [initialQuery, setInitialQuery] = useState<string | null>(null);
  const inputRef = useRef<HTMLInputElement>(null);
  function open() {
    if (inputRef.current) {
      inputRef.current.focus();
      inputRef.current.select();
      return;
    }
    const selected = handleRef.current?.getSelection() ?? "";
    setInitialQuery(/[\r\n]/.test(selected) ? "" : selected);
  }
  function close() {
    setInitialQuery(null);
    handleRef.current?.focus();
  }
  function onKeyDownCapture(event: KeyboardEvent) {
    if (
      isImeKey(event) ||
      !(event.target instanceof Node) ||
      !event.currentTarget.contains(event.target)
    )
      return;
    if (isFindKey(event)) {
      event.preventDefault();
      event.stopPropagation();
      open();
    } else if (event.key === "Escape" && initialQuery !== null) {
      event.preventDefault();
      event.stopPropagation();
      close();
    }
  }
  return { open, close, onKeyDownCapture, initialQuery, inputRef };
}
