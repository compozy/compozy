import { useContext, useEffect, useRef } from "react";
import { BrowserShellContext } from "../lib/browser-shell-keys";

export function useAddressFocus(active: boolean) {
  const field = useRef<HTMLInputElement>(null);
  const initialized = useRef(false);
  useEffect(() => {
    const node = field.current;
    if (!node || node.disabled || !active) return;
    if (!initialized.current) {
      node.focus();
      initialized.current = true;
    }
    function focus(event: KeyboardEvent) {
      if (
        (event.metaKey || event.ctrlKey) &&
        event.key.toLowerCase() === "l" &&
        node &&
        !node.closest("[inert]")
      ) {
        event.preventDefault();
        node.focus();
        node.select();
      }
    }
    window.addEventListener("keydown", focus);
    return () => window.removeEventListener("keydown", focus);
  }, [active]);
  const { startRequests } = useContext(BrowserShellContext);
  const answered = useRef(startRequests);
  useEffect(() => {
    if (!active || answered.current === startRequests) return;
    answered.current = startRequests;
    field.current?.focus();
    field.current?.select();
  }, [active, startRequests]);
  return field;
}
