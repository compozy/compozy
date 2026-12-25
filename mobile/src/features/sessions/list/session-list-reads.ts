import type {
  SessionListOrder,
  SessionListPage,
  SessionProjectOption,
  SessionsApi,
  SessionSummary,
} from "@/data/sessions";

/** What a complete read of one computer found. */
export interface ListRead {
  sessions: SessionSummary[];
  ancestors: SessionSummary[];
  /** Absent when the computer did not send its projects. */
  projects: readonly SessionProjectOption[] | undefined;
  nextCursor: string | null;
  /** More sessions need the user or work now than one page has. */
  moreActive: boolean;
}

/**
 * Reads the first pages of a computer. While the computer has more sessions, it also reads the ones
 * that are pinned, need the user, or work, because they can be past those pages.
 */
export async function readList(
  api: Pick<SessionsApi, "list">,
  computerId: string,
  { pages, order }: { pages: number; order: SessionListOrder }
): Promise<ListRead> {
  const rows = new Map<string, SessionSummary>();
  const ancestors = new Map<string, SessionSummary>();
  const keep = (page: SessionListPage) => {
    for (const session of page.sessions) rows.set(session.id, session);
    for (const session of page.ancestors ?? []) ancestors.set(session.id, session);
  };
  const loaded: SessionListPage[] = [];
  let cursor: string | null = null;
  for (let page = 0; page < pages; page += 1) {
    const result = await api.list(computerId, { cursor, order });
    loaded.push(result);
    cursor = result.nextCursor;
    if (!cursor) break;
  }
  let first: SessionListPage[] = [];
  let last: SessionListPage[] = [];
  let moreActive = false;
  if (cursor) {
    const [pinned, active] = await Promise.all([
      api.list(computerId, { pinned: true, order: { sort: "created" } }),
      api.list(computerId, { active: true }),
    ]);
    moreActive = active.nextCursor !== null;
    // The cache keeps only the first rows, so the pinned ones go first. The answers of these reads
    // are newer than the pages, so they also go last. A row keeps its first place.
    first = [pinned, active];
    last = [active, pinned];
  }
  for (const page of [...first, ...loaded, ...last]) keep(page);
  return {
    sessions: [...rows.values()],
    ancestors: [...ancestors.values()],
    projects: loaded.at(-1)?.projects,
    nextCursor: cursor,
    moreActive,
  };
}
