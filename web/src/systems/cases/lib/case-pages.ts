/** Attempts of long steps: the pages read for them, merged into the case that the screen shows. */
import { fetchCaseAttempts, type CaseScope } from "../adapters/cases-api";
import type { Attempt, Case } from "../types";

export const ATTEMPTS_PAGE = 50;

/** Step id to the number of pages that the reader asked for. */
export type WantedPages = Readonly<Record<string, number>>;

export interface StepPages {
  attempts: Attempt[];
  nextCursor: string;
  /** The pages this answer was asked for, so a newer request reads as loading. */
  requested: number;
  failed: boolean;
}

async function readStep(
  id: string,
  scope: CaseScope,
  stepId: string,
  requested: number,
  attemptId: string | undefined,
  signal: AbortSignal
): Promise<StepPages> {
  const read = async (left: number, cursor: string, attempts: Attempt[]): Promise<StepPages> => {
    try {
      // The cursor remembers the selected attempt, so only the first page names it.
      const extra = cursor ? { cursor } : attemptId ? { attempt_id: attemptId } : {};
      const page = await fetchCaseAttempts(
        id,
        scope,
        { step_id: stepId, limit: ATTEMPTS_PAGE, ...extra },
        signal
      );
      const all = [...attempts, ...page.attempts];
      return left > 1 && page.next_cursor
        ? read(left - 1, page.next_cursor, all)
        : { attempts: all, nextCursor: page.next_cursor, requested, failed: false };
    } catch (error) {
      if (signal.aborted) throw error;
      // The pages read before stay on screen.
      return { attempts, nextCursor: cursor, requested, failed: true };
    }
  };
  return read(requested, "", []);
}

export async function fetchStepPages(
  id: string,
  scope: CaseScope,
  wanted: WantedPages,
  attemptId: string | undefined,
  signal: AbortSignal
): Promise<Record<string, StepPages>> {
  const entries = await Promise.all(
    Object.entries(wanted).map(
      async ([stepId, pages]) =>
        [stepId, await readStep(id, scope, stepId, pages, attemptId, signal)] as const
    )
  );
  return Object.fromEntries(entries);
}

/** One row for each attempt id. The case detail is the newer read, so its row wins. */
function union(own: readonly Attempt[], more: readonly Attempt[]): Attempt[] {
  const known = new Set(own.map(attempt => attempt.id));
  return [...own, ...more.filter(attempt => !known.has(attempt.id))];
}

export function withStepPages(data: Case, pages: Record<string, StepPages> | undefined): Case {
  if (!pages) return data;
  return {
    ...data,
    steps: data.steps.map(step => {
      const read = pages[step.id];
      if (!read || read.attempts.length === 0) return step;
      const attempts = union(step.attempts, read.attempts);
      return {
        ...step,
        attempts,
        next_cursor:
          attempts.length < step.attempts_total ? read.nextCursor || undefined : undefined,
      };
    }),
  };
}

/** Adds one attempt that another read of the same case holds. */
export function withAttempt(data: Case, from: Case, attemptId: string): Case {
  for (const source of from.steps) {
    const attempt = source.attempts.find(item => item.id === attemptId);
    if (!attempt) continue;
    return {
      ...data,
      steps: data.steps.map(step =>
        step.id === source.id ? { ...step, attempts: union(step.attempts, [attempt]) } : step
      ),
    };
  }
  return data;
}
