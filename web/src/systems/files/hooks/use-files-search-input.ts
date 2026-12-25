import { useEffect, useRef, type ChangeEvent, type KeyboardEvent } from "react";
import { isImeKey } from "@compozy/ui";

import { hasKeyModifier } from "@compozy/ui";

import type { UseFilesSearchResult } from "./use-files-search";
import type { UseFilesSearchPrefsResult } from "./use-files-search-prefs";
import { useSearchHistoryCursor } from "./use-search-history-cursor";

/** Query focus, submission and history belong to the field. Results handle their own arrow keys. */
export function useFilesSearchInput(
  focusToken: number,
  search: Pick<UseFilesSearchResult, "draft" | "setDraft" | "submit">,
  prefs: Pick<UseFilesSearchPrefsResult, "history" | "recordQuery">
) {
  const inputRef = useRef<HTMLInputElement | null>(null);
  const history = useSearchHistoryCursor(prefs.history, search.setDraft);

  useEffect(() => {
    if (focusToken === 0) return;
    inputRef.current?.focus();
    inputRef.current?.select();
  }, [focusToken]);

  const onKeyDown = (event: KeyboardEvent<HTMLInputElement>) => {
    if (isImeKey(event)) return;
    if (event.key === "Enter") {
      event.preventDefault();
      search.submit();
      if (search.draft.trim()) prefs.recordQuery(search.draft);
    } else if ((event.key === "ArrowUp" || event.key === "ArrowDown") && !hasKeyModifier(event)) {
      event.preventDefault();
      history.step(event.key === "ArrowUp" ? 1 : -1);
    }
  };

  const onChange = (event: ChangeEvent<HTMLInputElement>) => {
    history.reset();
    search.setDraft(event.target.value);
  };

  return { inputRef, onChange, onKeyDown };
}
