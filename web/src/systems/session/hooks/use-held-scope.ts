import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import type { HeldActionScope } from "../adapters/held-actions-api";
import { useSessionRuntimeRenderContext } from "./use-session-runtime-render-context";

export function useHeldScope(): HeldActionScope {
  const runtime = useSessionRuntimeRenderContext();
  return {
    computerId: useCurrentComputerId(),
    sessionId: runtime?.sessionId ?? "",
    workspaceId: runtime?.workspaceId ?? "",
    profile: runtime?.sessionProfileName ?? "",
  };
}
