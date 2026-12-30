import { isEditableTarget } from "../lib/editable-target";
import { requestSessionComposerFocus } from "../lib/session-composer-focus";
import { type FocusEvent, useLayoutEffect, useRef } from "react";

// Focus only on a mode change. An incoming validation error must not move the cursor.
export function useHeldActionFocus(mode: "view" | "edit" | "deny") {
  const form = useRef<HTMLDivElement>(null);
  const editButton = useRef<HTMLButtonElement>(null);
  const denyButton = useRef<HTMLButtonElement>(null);
  const previous = useRef(mode);
  useLayoutEffect(() => {
    if (previous.current === mode) return;
    if (mode !== "view") form.current?.querySelector<HTMLElement>("input, textarea")?.focus();
    else if (previous.current === "edit") editButton.current?.focus();
    else if (previous.current === "deny") denyButton.current?.focus();
    previous.current = mode;
  }, [mode]);
  return { form, editButton, denyButton };
}

// A decision can remove a focused button before its receipt closes.
export function useHeldQueueFocus(
  sessionId: string,
  id: string,
  onEditingChange?: (editing: boolean) => void
) {
  const current = useRef<HTMLDivElement>(null);
  const owned = useRef(false);
  const previous = useRef(id);
  useLayoutEffect(() => {
    const last = previous.current;
    previous.current = id;
    if (!last || last === id || !owned.current) return;
    owned.current = false;
    const active = document.activeElement;
    if (active && active !== document.body && !current.current?.contains(active)) return;
    if (current.current) current.current.focus();
    else requestSessionComposerFocus(sessionId);
  }, [sessionId, id]);
  return {
    ref: current,
    onFocusCapture: (event: FocusEvent<HTMLDivElement>) => {
      onEditingChange?.(isEditableTarget(event.target));
      owned.current = true;
    },
    onBlurCapture: (event: FocusEvent<HTMLDivElement>) => {
      onEditingChange?.(false);
      if (event.relatedTarget && !event.currentTarget.contains(event.relatedTarget))
        owned.current = false;
    },
  };
}
