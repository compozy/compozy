import type { SessionSummary } from "@/data/sessions";

/** The profile that the list shows until the user chooses another one. */
export const DEFAULT_PROFILE = "default";

/** The profile of a session. A computer with an earlier release does not name the default one. */
export const profileOf = ({ profile_name: name }: Pick<SessionSummary, "profile_name">): string =>
  name || DEFAULT_PROFILE;

const kept = new WeakMap<readonly SessionSummary[], Map<string, SessionSummary[]>>();

/**
 * The sessions of one profile. Null keeps every profile. The rows that the phone still has of the
 * former choice, for example in the cache, stay out. The same rows give the same list.
 */
export function sessionsOfProfile(
  sessions: SessionSummary[],
  profile: string | null
): SessionSummary[] {
  if (profile === null || sessions.every(row => profileOf(row) === profile)) return sessions;
  const lists = kept.get(sessions) ?? new Map<string, SessionSummary[]>();
  kept.set(sessions, lists);
  const known = lists.get(profile) ?? sessions.filter(row => profileOf(row) === profile);
  lists.set(profile, known);
  return known;
}
