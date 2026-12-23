/** Stating and withdrawing a result replace each other's button, so focus moves to the new one. */
import { useEffect, useRef } from "react";

export function useStatementFocus(stated: boolean) {
  const button = useRef<HTMLButtonElement>(null);
  const last = useRef(stated);
  useEffect(() => {
    if (last.current === stated) return;
    last.current = stated;
    button.current?.focus();
  }, [stated]);
  return button;
}
