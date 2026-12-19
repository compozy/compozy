import { useCurrentComputerId } from "@/hooks/use-current-computer-id";

import { sessionBrowserAnnotations } from "../lib/session-browser-annotations";
import type { SessionBusyInputHandler } from "../types";
import { useSessionRuntimeRenderContext } from "./use-session-runtime-render-context";

export function useSessionBrowserComposer(sessionId: string, workspaceId?: string) {
  const browserScope = {
    profile: useSessionRuntimeRenderContext()?.sessionProfileName,
    workspaceId: workspaceId ?? "",
    computerId: useCurrentComputerId(),
  };
  function withAnnotations(send?: SessionBusyInputHandler): SessionBusyInputHandler | undefined {
    if (!send || !workspaceId) return send;
    return draft => {
      const browserAnnotations = sessionBrowserAnnotations(sessionId, browserScope);
      return send(browserAnnotations.length ? { ...draft, browserAnnotations } : draft);
    };
  }
  return { browserScope, withAnnotations };
}
