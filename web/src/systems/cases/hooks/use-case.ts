/** One case, read in the profile scope that is on screen. */
import { useQuery } from "@tanstack/react-query";

import { useProfileReadScope } from "@/systems/profiles";

import { caseOptions } from "../lib/query-options";

export function useCase(id: string, attemptId: string | undefined) {
  const { key, params } = useProfileReadScope();
  // The key is the case and the scope: a later selection stays on the client and reads nothing.
  return { query: useQuery(caseOptions(id, params, attemptId)), scopeKey: key };
}
