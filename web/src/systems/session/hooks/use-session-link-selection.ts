import { useState } from "react";
import { candidateKey, type SessionWorkCandidate } from "../lib/session-linked-work";

/** What was picked, plus the pasted match that ticks itself until it is unticked. */
export function useSessionLinkSelection(
  exact: SessionWorkCandidate | null,
  initial: readonly SessionWorkCandidate[] = []
) {
  const [picked, setPicked] = useState<readonly SessionWorkCandidate[]>(initial);
  const [declined, setDeclined] = useState<string | null>(null);
  const exactKey = exact ? candidateKey(exact) : null;
  const pickedExact = picked.some(candidate => candidateKey(candidate) === exactKey);
  const selected = exact && exactKey !== declined && !pickedExact ? [...picked, exact] : picked;
  return {
    selected,
    /** Narrows the selection to what is left; a pasted match that went through stays unticked. */
    keep: (remaining: readonly SessionWorkCandidate[]) => {
      setPicked(remaining);
      if (!remaining.some(item => candidateKey(item) === exactKey)) setDeclined(exactKey);
    },
    toggle: (candidate: SessionWorkCandidate) => {
      const key = candidateKey(candidate);
      if (key === exactKey) setDeclined(current => (current === key ? null : key));
      setPicked(current =>
        current.some(item => candidateKey(item) === key) || key === exactKey
          ? current.filter(item => candidateKey(item) !== key)
          : [...current, candidate]
      );
    },
  };
}
