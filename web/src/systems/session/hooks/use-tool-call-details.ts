import type { ToolEntryRevision } from "@compozy/client-core";
import { useLocale } from "@compozy/i18n/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useLayoutEffect, useRef, useState } from "react";

import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { useProfileSwitchEpoch } from "@/systems/profiles";
import { SESSION_HEAVY_CACHE_POLICY } from "../lib/session-query-policy";
import { sessionToolDetailOptions } from "../lib/query-options";
import { completeToolMessage, isCurrentToolEntry } from "../lib/session-tool-details";
import type { UIMessage } from "../types";
import { useSessionRuntimeRenderContext } from "./use-session-runtime-render-context";

const LOADING_DELAY_MS = 150;

/** Only mounted reference rows observe a detail query. Copy and Find join this same read. */
export function useToolCallDetails(
  message: UIMessage,
  revision: ToolEntryRevision,
  expanded: boolean,
  waitForView: boolean
) {
  const locale = useLocale();
  const client = useQueryClient();
  const computerId = useCurrentComputerId();
  const runtime = useSessionRuntimeRenderContext();
  const profileSwitch = useProfileSwitchEpoch();
  const scope = {
    ...revision,
    computerId,
    callId: message.id,
    workspaceId: runtime?.workspaceId ?? "",
    sessionId: runtime?.sessionId ?? "",
    profile: runtime?.sessionProfileName ?? "",
    profileSwitch,
  };
  const options = sessionToolDetailOptions(scope);
  const key = JSON.stringify(options.queryKey);
  const current = useRef<string | null>(null);
  useLayoutEffect(() => {
    current.current = key;
    return () => {
      current.current = null;
    };
  }, [key]);

  const placeholder = useRef<HTMLDivElement>(null);
  const [visible, setVisible] = useState(false);
  const observe = waitForView && !visible && typeof IntersectionObserver !== "undefined";
  useEffect(() => {
    if (!observe || !expanded || !placeholder.current) return;
    const observer = new IntersectionObserver(entries => {
      if (entries.some(entry => entry.isIntersecting)) setVisible(true);
    });
    observer.observe(placeholder.current);
    return () => observer.disconnect();
  }, [expanded, observe]);

  const enabled = Boolean(runtime) && expanded && !observe;
  const query = useQuery({
    ...options,
    enabled,
    // A closed card that has never loaded owns no result to retain.
    gcTime: enabled ? options.gcTime : SESSION_HEAVY_CACHE_POLICY.gcTime,
  });
  const loading = enabled && query.isPending;
  const [spinnerKey, setSpinnerKey] = useState<string | null>(null);
  useEffect(() => {
    if (!loading) return;
    const timer = window.setTimeout(() => setSpinnerKey(key), LOADING_DELAY_MS);
    return () => {
      window.clearTimeout(timer);
      setSpinnerKey(null);
    };
  }, [loading, key]);

  const read = async () => {
    if (!runtime || current.current !== key) throw new DOMException("Aborted", "AbortError");
    const part = await client.fetchQuery(options);
    if (current.current !== key || !isCurrentToolEntry(client, scope)) {
      throw new DOMException("Aborted", "AbortError");
    }
    return completeToolMessage(message, part, locale);
  };

  return {
    placeholder,
    message: query.data ? completeToolMessage(message, query.data, locale) : undefined,
    read,
    loading: loading && spinnerKey === key,
    failed: query.isError || !runtime,
    retry: () => void query.refetch(),
  };
}
