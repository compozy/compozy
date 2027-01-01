import { useState } from "react";

import { parseAutomaticLimit } from "../lib/agent-capacity";

export interface AutomaticLimitDraft {
  text: string;
  /** True after the operator types, until a commit or a discard. */
  edited: boolean;
  invalid: boolean;
  edit: (text: string) => void;
  discard: () => void;
  /** Sends a valid limit that changed. An invalid text stays in the field. */
  commit: () => void;
}

/** The text that the operator types for an automatic limit. An empty text is the calculated limit. */
export function useAutomaticLimitDraft(
  configured: number,
  onChange: (limit: number) => void
): AutomaticLimitDraft {
  const [draft, setDraft] = useState<string | null>(null);
  const saved = configured > 0 ? String(configured) : "";
  const text = draft ?? saved;
  const limit = parseAutomaticLimit(text);

  return {
    text,
    edited: draft !== null,
    invalid: limit === null,
    edit: setDraft,
    discard: () => setDraft(null),
    commit: () => {
      if (limit === null) return;
      setDraft(null);
      if (limit !== configured) onChange(limit);
    },
  };
}
