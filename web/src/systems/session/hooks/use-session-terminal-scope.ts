import { useQuery } from "@tanstack/react-query";

import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import type { ComputerId } from "@/lib/computer-scope";

import { useSessionRuntimeRenderContext } from "./use-session-runtime-render-context";
import { sessionDetailOptions } from "../lib/query-options";

/** Resolves the profile-owned terminal scope for the transcript being rendered. */
export function useSessionTerminalScope(): {
  workspaceId: string;
  profile: string;
  computerId: ComputerId;
} | null {
  const runtime = useSessionRuntimeRenderContext();
  const computerId = useCurrentComputerId();
  const resolved = runtime?.sessionResolved === true;
  const { data: session } = useQuery({
    ...sessionDetailOptions(runtime?.workspaceId ?? "", runtime?.sessionId ?? "", computerId),
    enabled: !resolved && Boolean(runtime?.workspaceId && runtime?.sessionId),
    refetchInterval: false,
  });
  const profile = resolved ? runtime?.sessionProfileName : session?.profile_name;
  return runtime && profile ? { workspaceId: runtime.workspaceId, profile, computerId } : null;
}
