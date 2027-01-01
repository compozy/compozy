import type {
  SessionListOptions,
  SessionListOrder,
  SessionListPage,
  SessionProjectOption,
  SessionsApi,
  SessionSummary,
} from "@/data/sessions";

import { profileOf } from "./session-profiles";

/** What a complete read of one computer found. */
export interface ListRead {
  sessions: SessionSummary[];
  ancestors: SessionSummary[];
  /** Absent when the computer did not send its projects. */
  projects: readonly SessionProjectOption[] | undefined;
  nextCursor: string | null;
  /** More sessions need the user or work now than one page has. */
  moreActive: boolean;
  /**
   * Sessions of the profiles that the list leaves out: the ones that need the user or work now, and
   * the always-on agents, because a message can name one.
   */
  otherProfiles: SessionSummary[];
}

export interface ListReadInput {
  pages: number;
  order: SessionListOrder;
  /** The only profile of the list. Null reads every profile. */
  profile: string | null;
  /** The computer can list only its always-on agents. */
  readsAlwaysOn: boolean;
  /** The computer has sessions of another profile than the one of the list. */
  hasOtherProfiles: boolean;
}

type ListApi = Pick<SessionsApi, "list">;

/** The largest page of the computer. */
const LARGE_PAGE = 100;
/** The pages that look for the profiles of a computer. */
const PROFILE_PAGES = 5;
/** A computer that always answers with one more page does not hold the list. */
const ALWAYS_ON_PAGES = 20;

async function pagesOf(
  api: ListApi,
  computerId: string,
  options: SessionListOptions,
  limit: number
): Promise<SessionListPage[]> {
  const pages: SessionListPage[] = [];
  let cursor: string | null = null;
  for (let page = 0; page < limit; page += 1) {
    const result: SessionListPage = await api.list(computerId, { ...options, cursor });
    pages.push(result);
    cursor = result.nextCursor;
    if (!cursor) break;
  }
  return pages;
}

/** Every always-on agent of the computer, whatever its age or state. */
async function alwaysOnPage(
  api: ListApi,
  computerId: string,
  scope: Pick<SessionListOptions, "profile">
): Promise<SessionListPage> {
  const pages = await pagesOf(
    api,
    computerId,
    { ...scope, alwaysOn: true, order: { sort: "created" }, limit: LARGE_PAGE },
    ALWAYS_ON_PAGES
  );
  return {
    // A computer that does not know the filter answers with its other sessions too.
    sessions: pages.flatMap(page => page.sessions).filter(row => row.instance_summary),
    ancestors: pages.flatMap(page => page.ancestors ?? []),
    nextCursor: null,
  };
}

const NO_PAGE: SessionListPage = { sessions: [], nextCursor: null };

/**
 * Reads the first pages of a computer. While the computer has more sessions, it also reads the ones
 * that are pinned, need the user, or work, and every always-on agent, because they can be past
 * those pages. The active sessions of every profile come with each read, because a new one can belong
 * to a profile that the phone does not know yet.
 */
export async function readList(
  api: ListApi,
  computerId: string,
  { pages, order, profile, readsAlwaysOn, hasOtherProfiles }: ListReadInput
): Promise<ListRead> {
  const scope = profile === null ? {} : { profile };
  const inList = (row: SessionSummary) => profile === null || profileOf(row) === profile;
  const rows = new Map<string, SessionSummary>();
  const ancestors = new Map<string, SessionSummary>();
  const keep = (page: SessionListPage) => {
    for (const session of page.sessions) rows.set(session.id, session);
    for (const session of page.ancestors ?? []) ancestors.set(session.id, session);
  };
  const [loaded, elsewhere] = await Promise.all([
    pagesOf(api, computerId, { ...scope, order }, pages),
    profile === null ? NO_PAGE : api.list(computerId, { active: true }),
  ]);
  const readsOthers =
    profile !== null && (hasOtherProfiles || !elsewhere.sessions.every(row => inList(row)));
  const cursor = loaded.at(-1)?.nextCursor ?? null;
  let first: SessionListPage[] = [];
  let last: SessionListPage[] = [];
  let moreActive = false;
  const [pinned, active, agents] = await Promise.all([
    cursor ? api.list(computerId, { ...scope, pinned: true, order: { sort: "created" } }) : null,
    cursor ? api.list(computerId, { ...scope, active: true }) : null,
    readsAlwaysOn && (cursor || readsOthers)
      ? alwaysOnPage(api, computerId, readsOthers ? {} : scope)
      : NO_PAGE,
  ]);
  if (pinned && active) {
    moreActive = active.nextCursor !== null;
    const alwaysOn = {
      ...agents,
      sessions: agents.sessions.filter(inList),
      ancestors: agents.ancestors?.filter(inList),
    };
    // The cache keeps only the first rows, so the pinned ones go first. The answers of these reads
    // are newer than the pages, so they also go last. A row keeps its first place.
    first = [pinned, alwaysOn, active];
    last = [active, alwaysOn, pinned];
  }
  for (const page of [...first, ...loaded, ...last]) keep(page);
  const others = [...elsewhere.sessions, ...agents.sessions].filter(row => !inList(row));
  return {
    sessions: [...rows.values()],
    ancestors: [...ancestors.values()],
    projects: loaded.at(-1)?.projects,
    nextCursor: cursor,
    moreActive: moreActive || elsewhere.nextCursor !== null,
    otherProfiles: [...new Map(others.map(row => [row.id, row])).values()],
  };
}

/** The profiles of these sessions, by name. */
export const profileNames = (
  sessions: readonly SessionSummary[],
  known: readonly string[] = []
): string[] => [...new Set([...known, ...sessions.map(profileOf)])].sort();

/**
 * The profiles that have a session on the computer. A phone cannot ask for the list of profiles, so
 * their names come from the latest sessions. With `more`, an older session can have another one.
 */
export async function readProfiles(
  api: ListApi,
  computerId: string
): Promise<{ names: string[]; more: boolean }> {
  const pages = await pagesOf(
    api,
    computerId,
    { order: { sort: "last_activity" }, limit: LARGE_PAGE },
    PROFILE_PAGES
  );
  return {
    names: profileNames(pages.flatMap(page => page.sessions)),
    more: (pages.at(-1)?.nextCursor ?? null) !== null,
  };
}
