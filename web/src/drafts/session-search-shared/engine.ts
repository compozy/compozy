/**
 * The draft's stand-in for the daemon's search: the same query language, one result for each
 * session, and the same order rules, over the fixture corpus.
 */
import { projectName } from "../session-list-filter-kit/fixtures";
import { ago, CORPUS } from "./corpus";
import { contains, fold, markTerms, matchesAll, parseQuery, snippet } from "./text";
import type {
  CorpusMessage,
  CorpusSession,
  MessageHit,
  SearchAnswer,
  SearchFilter,
  SearchMatch,
  SessionHit,
  TargetHit,
} from "./types";

const AUTHOR_WEIGHT = { operator: 1.35, agent: 1, other: 0.6 } as const;
const DAY = 24 * 60;

export interface SearchOptions {
  /** One project, or every project. */
  project?: string;
  archive?: "include" | "only";
}

function authorWeight(message: CorpusMessage): number {
  return typeof message.author === "string" ? AUTHOR_WEIGHT[message.author] : AUTHOR_WEIGHT.other;
}

function toMatch(message: CorpusMessage, terms: readonly string[]): SearchMatch {
  return {
    sequence: message.sequence,
    author: message.author,
    at: ago(message.minutes),
    segments: snippet(message.text, terms),
    child: message.child,
  };
}

function names(key: SearchFilter["key"]): string[] | null {
  if (key === "project") return CORPUS.map(entry => projectName(entry.session.workspace_id));
  if (key === "agent") return CORPUS.map(entry => entry.session.agent_name ?? "");
  return null;
}

function checked(filter: SearchFilter): SearchFilter {
  const known = names(filter.key);
  if (!known || known.some(name => contains(name, filter.value))) return filter;
  return { ...filter, status: "unknown_value" };
}

function sessionPasses(entry: CorpusSession, filter: SearchFilter): boolean {
  const { session } = entry;
  const value = fold(filter.value);
  if (filter.key === "project") return fold(projectName(session.workspace_id)).includes(value);
  if (filter.key === "agent") return fold(session.agent_name ?? "").includes(value);
  if (filter.key !== "is") return true;
  if (value === "archived") return session.archived_at !== null;
  if (value === "later") return Boolean(session.later);
  return session.archived_at === null && !session.later;
}

function messagePasses(message: CorpusMessage, filter: SearchFilter): boolean {
  if (filter.key === "from") {
    return message.author === (filter.value === "me" ? "operator" : "agent");
  }
  const age = /^(\d+)([dw])$/.exec(filter.value);
  if (!age || (filter.key !== "before" && filter.key !== "after")) return true;
  const limit = Number(age[1]) * (age[2] === "w" ? 7 : 1) * DAY;
  return filter.key === "after" ? message.minutes <= limit : message.minutes > limit;
}

function byScore(left: { score: number }, right: { score: number }) {
  return right.score - left.score;
}

function targetHits(entries: readonly CorpusSession[], filters: readonly SearchFilter[]) {
  const wanted = filters.filter(filter => filter.key === "file" || filter.key === "cmd");
  const hits: TargetHit[] = [];
  for (const entry of entries) {
    const target = entry.targets?.find(item =>
      wanted.every(filter => filter.key === item.kind && matchesAll(item.target, [filter.value]))
    );
    if (!target) continue;
    hits.push({
      session: entry.session,
      target,
      segments: markTerms(
        target.target,
        wanted.map(filter => filter.value)
      ),
      at: ago(target.minutes),
    });
  }
  return hits.sort((left, right) => left.target.minutes - right.target.minutes);
}

export function matchesOf(entry: CorpusSession, query: string): SearchMatch[] {
  const { terms, filters } = parseQuery(query);
  const matches: SearchMatch[] = [];
  for (const message of entry.messages) {
    if (!matchesAll(message.text, terms)) continue;
    if (filters.every(filter => messagePasses(message, filter))) {
      matches.push(toMatch(message, terms));
    }
  }
  return matches;
}

/** The match that stands for the session: your words first, then the newer ones. */
function bestOf(entry: CorpusSession, matches: readonly SearchMatch[]) {
  const messages = new Map(entry.messages.map(message => [message.sequence, message]));
  let best: { match: SearchMatch; score: number } | null = null;
  for (const match of matches) {
    const message = messages.get(match.sequence);
    if (!message) continue;
    const score =
      (1 + Math.log2(1 + matches.length)) *
      authorWeight(message) *
      (1 / (1 + message.minutes / (30 * DAY)));
    if (!best || score > best.score) best = { match, score };
  }
  return best;
}

export function search(query: string, options: SearchOptions = {}): SearchAnswer {
  const parsed = parseQuery(query);
  const { terms } = parsed;
  const filters = parsed.filters.map(checked);
  const empty: SearchAnswer = { terms, filters, sessions: [], messages: [], targets: [] };
  if (filters.some(filter => filter.status !== "applied")) return empty;
  const entries = CORPUS.filter(
    entry =>
      (!options.project || projectName(entry.session.workspace_id) === options.project) &&
      (options.archive !== "only" || entry.session.archived_at !== null) &&
      filters.every(filter => sessionPasses(entry, filter))
  );
  if (terms.length === 0) return { ...empty, targets: targetHits(entries, filters) };

  const onlyMessages = filters.some(filter => ["from", "before", "after"].includes(filter.key));
  const sessions: SessionHit[] = [];
  const messages: MessageHit[] = [];
  for (const entry of entries) {
    const matches = matchesOf(entry, query);
    const title = entry.session.name ?? "";
    if (!onlyMessages && matchesAll(title, terms)) {
      const recency = Date.parse(entry.session.updated_at) / 1e12;
      sessions.push({
        session: entry.session,
        titleSegments: markTerms(title, terms),
        matchCount: matches.length,
        score: recency,
      });
      continue;
    }
    const best = bestOf(entry, matches);
    if (!best) continue;
    messages.push({
      session: entry.session,
      match: best.match,
      matchCount: matches.length,
      score: best.score,
    });
  }
  return {
    ...empty,
    sessions: sessions.sort(byScore),
    messages: messages.sort(byScore),
  };
}
