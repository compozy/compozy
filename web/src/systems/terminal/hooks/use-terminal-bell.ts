import { useState, useSyncExternalStore } from "react";

function subscribeFocus(notify: () => void) {
  window.addEventListener("focus", notify);
  window.addEventListener("blur", notify);
  document.addEventListener("visibilitychange", notify);
  return () => {
    window.removeEventListener("focus", notify);
    window.removeEventListener("blur", notify);
    document.removeEventListener("visibilitychange", notify);
  };
}

function pageFocused() {
  return !document.hidden && document.hasFocus();
}

/** One silent, transient cue per mounted PTY. Focus acknowledges the entire burst. */
export function useTerminalBell(focused: boolean) {
  const [unread, setUnread] = useState(false);
  const foreground = useSyncExternalStore(subscribeFocus, pageFocused, () => false);
  if (unread && focused && foreground) setUnread(false);
  return {
    unread,
    onBell() {
      if (!focused || !pageFocused()) setUnread(true);
    },
  };
}
