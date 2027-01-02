import { useQuery } from "@tanstack/react-query";

import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import type { ComputerId } from "@/lib/computer-scope";

import { earlierQuestions } from "../lib/earlier-questions";
import { sessionDetailOptions } from "../lib/query-options";
import type { ClarificationPending } from "../types";

const NO_QUESTIONS: readonly ClarificationPending[] = [];

/**
 * The open questions from before a restart. They come with the session that the surface already
 * loads, so this observer starts no request.
 */
export function useEarlierQuestions(
  workspaceId: string,
  sessionId: string,
  computerId?: ComputerId
): readonly ClarificationPending[] {
  const { data } = useQuery({
    ...sessionDetailOptions(workspaceId, sessionId, useCurrentComputerId(computerId)),
    select: earlierQuestions,
    enabled: false,
  });
  return data ?? NO_QUESTIONS;
}
