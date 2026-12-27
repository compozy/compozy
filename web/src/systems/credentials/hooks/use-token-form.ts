import { useState } from "react";

import type { SourceChange, SourceProblem } from "../lib/source-change";

/** A token that a person pastes one time. The form drops it after each answer. */
export function useTokenForm(send: (token: string) => Promise<SourceChange>, onSaved?: () => void) {
  const [token, setToken] = useState("");
  const [sending, setSending] = useState(false);
  const [problem, setProblem] = useState<SourceProblem | null>(null);
  const submit = async () => {
    const pasted = token.trim();
    if (pasted === "" || sending) return;
    setSending(true);
    setProblem(null);
    const change = await send(pasted).finally(() => {
      setToken("");
      setSending(false);
    });
    if (change.kind === "saved") onSaved?.();
    else setProblem(change);
  };
  return {
    token,
    setToken,
    sending,
    problem,
    canSubmit: token.trim() !== "" && !sending,
    submit: () => void submit(),
    clear: () => {
      setToken("");
      setProblem(null);
    },
  };
}

export type TokenForm = ReturnType<typeof useTokenForm>;
