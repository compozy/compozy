/** The open confirmation, its note and where the focus goes, for the result control of a case. */
import { useEffect, useRef, useState } from "react";

import { operatorStatement } from "../lib/statement";
import type { Case, CaseOutcome, StatementKind } from "../types";
import { useStateResult } from "./use-state-result";

export function useStateResultControl(data: Case) {
  const result = useStateResult(data.id);
  const [kind, setKind] = useState<StatementKind | null>(null);
  const [note, setNote] = useState("");
  const holderRef = useRef<HTMLSpanElement | null>(null);
  /** A choice was made in the menu, so the menu must not take the focus back. */
  const chosenRef = useRef(false);
  const refocus = useRef(false);
  const mine = operatorStatement(data);
  const mode = mine ? "withdraw" : "state";

  // A write swaps one button for the other, which would leave the focus on nothing.
  useEffect(() => {
    if (!refocus.current) return;
    const focused = document.activeElement;
    if (focused !== document.body && !holderRef.current?.contains(focused)) return;
    refocus.current = false;
    holderRef.current?.querySelector("button")?.focus();
  }, [mode]);

  const close = () => {
    setKind(null);
    result.clearError();
  };

  return {
    result,
    mine,
    kind,
    note,
    setNote,
    holderRef,
    chosenRef,
    close,
    menuToggled: (open: boolean) => {
      if (open) chosenRef.current = false;
    },
    choose: (value: StatementKind) => {
      chosenRef.current = true;
      setKind(value);
    },
    cancel: () => {
      setNote("");
      close();
    },
    confirm: async () => {
      if (!kind) return;
      refocus.current = true;
      if (!(await result.state(kind, note))) return;
      setNote("");
      close();
    },
    withdraw: (stated: CaseOutcome) => {
      refocus.current = true;
      void result.withdraw(stated);
    },
  };
}
