import { getLocale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/browser";
import { useEffect, useRef, useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { toast } from "@compozy/ui";
import { browserApi } from "../adapters/browser-api";
import type { BrowserScope } from "../types";

export function useBrowserFindBar(scope: BrowserScope, tabId: string, documentKey: number) {
  const locale = useLocale();

  const [text, setText] = useState("");
  const debounce = useRef<number | undefined>(undefined);
  const request = useRef<AbortController | null>(null);
  const { workspaceId, computerId, profile } = scope;
  const searching = Boolean(text.trim());
  // react-doctor-disable-next-line react-doctor/query-mutation-missing-invalidation -- Find only moves a page highlight. It does not change a tab snapshot or journal row.
  const { mutate, reset, data, isPending, error, context } = useMutation({
    onMutate: () => documentKey,
    mutationFn: ({ query, direction }: { query: string; direction: "forward" | "backward" }) => {
      request.current?.abort();
      request.current = new AbortController();
      return browserApi.find(scope, tabId, { query, direction }, request.current.signal);
    },
  });
  useEffect(() => {
    if (!searching) return;
    return () => {
      if (!request.current) return;
      request.current.abort();
      request.current = null;
      void browserApi
        .find({ workspaceId, computerId, profile }, tabId, { direction: "close" })
        .catch(() =>
          toast.error(m.browser_could_not_clear_the_search_highlight({}, { locale: getLocale() }))
        );
    };
  }, [searching, workspaceId, computerId, profile, tabId]);
  useEffect(() => {
    if (!searching) return;
    debounce.current = window.setTimeout(() => mutate({ query: text, direction: "forward" }), 250);
    return () => {
      window.clearTimeout(debounce.current);
      request.current?.abort();
    };
  }, [text, searching, mutate]);
  const move = (delta: number) => {
    if (!searching || isPending) return;
    window.clearTimeout(debounce.current);
    mutate({ query: text, direction: delta < 0 ? "backward" : "forward" });
  };
  // The query stays when the page opens another document. The old match does not.
  const current = context === documentKey;
  const found = current ? data : undefined;
  const result =
    found &&
    (found.count === 0 && !found.truncated
      ? m.browser_no_match({}, { locale })
      : found.active_index + "/" + found.count + (found.truncated ? "+" : ""));
  return {
    text,
    highlight: found?.highlight,
    result: current && error ? m.browser_find_unavailable({}, { locale }) : result,
    busy: isPending,
    onChange(value: string) {
      reset();
      setText(value);
    },
    onMove: move,
  };
}
