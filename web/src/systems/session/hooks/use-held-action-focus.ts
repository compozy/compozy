import { useLayoutEffect, useRef } from "react";

// Focus only on a mode change. An incoming validation error must not move the cursor.
export function useHeldActionFocus(mode: "view" | "edit" | "deny") {
  const form = useRef<HTMLDivElement>(null);
  const editButton = useRef<HTMLButtonElement>(null);
  const denyButton = useRef<HTMLButtonElement>(null);
  const previous = useRef(mode);
  useLayoutEffect(() => {
    if (mode !== "view") form.current?.querySelector<HTMLElement>("input, textarea")?.focus();
    else if (previous.current === "edit") editButton.current?.focus();
    else if (previous.current === "deny") denyButton.current?.focus();
    previous.current = mode;
  }, [mode]);
  return { form, editButton, denyButton };
}
