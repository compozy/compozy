import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/site_blog";

/** Client-safe view model for the blog front page: entries, filters, months and topics. */

export interface BlogEntryCover {
  src: string;
  alt: string;
  width: number;
  height: number;
  blurDataURL?: string;
}

/** One post as the front page and the cards see it; serializable, without the MDX body. */
export interface BlogEntry {
  slug: string;
  permalink: string;
  title: string;
  description: string;
  date: string;
  updated?: string;
  category: string;
  tags: string[];
  featured: boolean;
  minutes: number;
  /** Stable issue number: the oldest post is 01. */
  number: string;
  cover: BlogEntryCover;
}

export interface BlogFilters {
  category: string | null;
  topic: string | null;
  query: string;
}

export interface BlogMonth {
  label: string;
  entries: BlogEntry[];
}

export interface BlogTopic {
  tag: string;
  count: number;
}

export function monthOf(iso: string, locale: Locale = "en"): string {
  return new Date(iso).toLocaleDateString(locale, {
    month: "long",
    year: "numeric",
    timeZone: "UTC",
  });
}

export function formatPostDate(iso: string, locale: Locale = "en"): string {
  return new Date(iso).toLocaleDateString(locale, {
    month: "short",
    day: "numeric",
    year: "numeric",
    timeZone: "UTC",
  });
}

/** Consecutive entries that share a month, in the order given. */
export function groupByMonth(entries: readonly BlogEntry[], locale: Locale = "en"): BlogMonth[] {
  const months = new Map<string, BlogEntry[]>();
  for (const entry of entries) {
    const label = monthOf(entry.date, locale);
    months.set(label, [...(months.get(label) ?? []), entry]);
  }
  return Array.from(months, ([label, list]) => ({ label, entries: list }));
}

/** The most used tags, most used first, ties alphabetical. */
export function topTopics(entries: readonly BlogEntry[], limit = 8): BlogTopic[] {
  const counts = new Map<string, number>();
  for (const entry of entries)
    for (const tag of entry.tags) counts.set(tag, (counts.get(tag) ?? 0) + 1);
  return Array.from(counts, ([tag, count]) => ({ tag, count }))
    .toSorted((a, b) => b.count - a.count || a.tag.localeCompare(b.tag))
    .slice(0, limit);
}

export function topicLabel(tag: string, locale: Locale = "en"): string {
  switch (tag) {
    case "agent-architecture":
      return m.site_blog_topic_agent_architecture({}, { locale });
    case "agent-operating-system":
      return m.site_blog_topic_agent_operating_system({}, { locale });
    case "agent-orchestration":
      return m.site_blog_topic_agent_orchestration({}, { locale });
    case "automation":
      return m.site_blog_topic_automation({}, { locale });
    case "beta":
      return m.site_blog_topic_beta({}, { locale });
    case "code-review":
      return m.site_blog_topic_code_review({}, { locale });
    case "coding-agents":
      return m.site_blog_topic_coding_agents({}, { locale });
    case "compozy-pro":
      return "Compozy Pro";
    case "developer-workflow":
      return m.site_blog_topic_developer_workflow({}, { locale });
    case "durable-execution":
      return m.site_blog_topic_durable_execution({}, { locale });
    case "engineering-decisions":
      return m.site_blog_topic_engineering_decisions({}, { locale });
    case "evaluation":
      return m.site_blog_topic_evaluation({}, { locale });
    case "extensibility":
      return m.site_blog_topic_extensibility({}, { locale });
    case "git":
      return "Git";
    case "graph-editor":
      return m.site_blog_topic_graph_editor({}, { locale });
    case "langchain":
      return "LangChain";
    case "langgraph":
      return "LangGraph";
    case "launch":
      return m.site_blog_topic_launch({}, { locale });
    case "local-gateway":
      return m.site_blog_topic_local_gateway({}, { locale });
    case "loop-editor":
      return m.site_blog_topic_loop_editor({}, { locale });
    case "permissions":
      return m.site_blog_topic_permissions({}, { locale });
    case "python":
      return "Python";
    case "recovery":
      return m.site_blog_topic_recovery({}, { locale });
    case "release":
      return m.site_blog_topic_release({}, { locale });
    case "reliability":
      return m.site_blog_topic_reliability({}, { locale });
    case "remote-computers":
      return m.site_blog_topic_remote_computers({}, { locale });
    case "runtime":
      return m.site_blog_topic_runtime({}, { locale });
    case "sessions":
      return m.site_blog_topic_sessions({}, { locale });
    case "ssh":
      return "SSH";
    case "technical-writing":
      return m.site_blog_topic_technical_writing({}, { locale });
    case "webhooks":
      return m.site_blog_topic_webhooks({}, { locale });
    default:
      return tag.replace(/-/g, " ");
  }
}

export function isFiltering(filters: BlogFilters): boolean {
  return Boolean(filters.category || filters.topic || filters.query.trim());
}

export function filterEntries(
  entries: readonly BlogEntry[],
  filters: BlogFilters,
  locale: Locale = "en"
): BlogEntry[] {
  const needle = filters.query.trim().toLowerCase();
  return entries.filter(
    entry =>
      (!filters.category || entry.category === filters.category) &&
      (!filters.topic || entry.tags.includes(filters.topic)) &&
      (!needle ||
        `${entry.title} ${entry.description} ${entry.tags.join(" ")} ${entry.tags.map(tag => topicLabel(tag, locale)).join(" ")}`
          .toLowerCase()
          .includes(needle))
  );
}
