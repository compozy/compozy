import { useQuery } from "@tanstack/react-query";

import type { ComputerId } from "@/lib/computer-scope";

import { sessionAgentMainsOptions } from "../lib/query-options";
import type { SessionAgentMain } from "../types";

/**
 * The always-on mains of one profile, read only where the instances read was `refused`. `mains` stays
 * undefined until the daemon answers, and on an older computer that has no such read.
 */
export function useSessionAgentMains(
  profile: string,
  computerId: ComputerId | undefined,
  refused: boolean
): { mains: readonly SessionAgentMain[] | undefined; pending: boolean } {
  const enabled = refused && profile !== "";
  const query = useQuery({ ...sessionAgentMainsOptions(profile, computerId), enabled });
  return { mains: query.data, pending: enabled && query.isPending };
}
