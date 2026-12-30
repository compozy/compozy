import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/site_changelog";
import type { ChangelogHeading, ChangelogChannel } from "./types";

interface ParsedSemver {
  major: number;
  minor: number;
  patch: number;
  prerelease: Array<number | string>;
}

const SEMVER_PATTERN = /^v(\d+)\.(\d+)\.(\d+)(?:-([0-9A-Za-z.-]+))?$/;
const HEADING_PATTERN = /^(#{2,6})\s+(.+?)\s*$/;
const NOTE_HEADLINE_PATTERN = /^#####\s+(.+?)\s*#*\s*$/;
const TERMINAL_PUNCTUATION_PATTERN = /[.!?]$/;
const PULL_REQUEST_PATTERN = /#(\d{1,7})\b/g;

function parseSemver(tag: string): ParsedSemver | null {
  const match = SEMVER_PATTERN.exec(tag);
  if (!match) return null;

  return {
    major: Number(match[1]),
    minor: Number(match[2]),
    patch: Number(match[3]),
    prerelease: (match[4] ?? "")
      .split(".")
      .filter(Boolean)
      .map(identifier => {
        return /^\d+$/.test(identifier) ? Number(identifier) : identifier;
      }),
  };
}

function compareIdentifier(left: number | string, right: number | string): number {
  if (typeof left === "number" && typeof right === "number") return left - right;
  if (typeof left === "number") return -1;
  if (typeof right === "number") return 1;
  return left.localeCompare(right);
}

export function compareReleaseTags(leftTag: string, rightTag: string): number | null {
  const left = parseSemver(leftTag);
  const right = parseSemver(rightTag);
  if (!left || !right) return null;

  for (const key of ["major", "minor", "patch"] as const) {
    const difference = left[key] - right[key];
    if (difference !== 0) return difference;
  }

  if (left.prerelease.length === 0 && right.prerelease.length === 0) return 0;
  if (left.prerelease.length === 0) return 1;
  if (right.prerelease.length === 0) return -1;

  const identifierCount = Math.max(left.prerelease.length, right.prerelease.length);
  for (let index = 0; index < identifierCount; index += 1) {
    const leftIdentifier = left.prerelease[index];
    const rightIdentifier = right.prerelease[index];
    if (leftIdentifier === undefined) return -1;
    if (rightIdentifier === undefined) return 1;
    const difference = compareIdentifier(leftIdentifier, rightIdentifier);
    if (difference !== 0) return difference;
  }

  return 0;
}

export function releaseTagIsAtOrAfter(tag: string, cutoff: string): boolean {
  const comparison = compareReleaseTags(tag, cutoff);
  return comparison !== null && comparison >= 0;
}

export function releaseTagIsBefore(tag: string, cutoff: string): boolean {
  const comparison = compareReleaseTags(tag, cutoff);
  return comparison !== null && comparison < 0;
}

export function channelFromReleaseTag(tag: string, prerelease: boolean): ChangelogChannel {
  if (!prerelease) return "stable";
  if (/-beta(?:\.|$)/i.test(tag)) return "beta";
  if (/-alpha(?:\.|$)/i.test(tag)) return "alpha";
  return "prerelease";
}

function plainMarkdownText(input: string): string {
  return input
    .replace(/!\[([^\]]*)\]\([^)]*\)/g, "$1")
    .replace(/\[([^\]]+)\]\([^)]*\)/g, "$1")
    .replace(/[*_~`>#]/g, "")
    .replace(/<[^>]+>/g, "")
    .replace(/\s+/g, " ")
    .trim();
}

function truncateAtWord(input: string, limit = 220): string {
  if (input.length <= limit) return input;
  const candidate = input.slice(0, limit + 1);
  const boundary = candidate.lastIndexOf(" ");
  return `${candidate.slice(0, boundary > 0 ? boundary : limit).trim()}…`;
}

function firstParagraph(
  lines: string[],
  startIndex: number
): { text: string; lineIndex: number } | null {
  for (let index = startIndex; index < lines.length; index += 1) {
    const line = lines[index]?.trim() ?? "";
    if (!line || HEADING_PATTERN.test(line) || /^[-*+]\s+/.test(line)) continue;

    const paragraph = [line];
    for (let nextIndex = index + 1; nextIndex < lines.length; nextIndex += 1) {
      const nextLine = lines[nextIndex]?.trim() ?? "";
      if (!nextLine || HEADING_PATTERN.test(nextLine) || /^[-*+]\s+/.test(nextLine)) break;
      paragraph.push(nextLine);
    }
    return { text: plainMarkdownText(paragraph.join(" ")), lineIndex: index };
  }
  return null;
}

function enclosingNoteHeadline(
  lines: string[],
  startIndex: number,
  paragraphLineIndex: number
): string | null {
  for (let index = paragraphLineIndex - 1; index >= startIndex; index -= 1) {
    const line = lines[index]?.trim() ?? "";
    if (!line) continue;
    const noteMatch = NOTE_HEADLINE_PATTERN.exec(line);
    if (noteMatch?.[1]) return plainMarkdownText(noteMatch[1]);
    const headingMatch = HEADING_PATTERN.exec(line);
    if (headingMatch && (headingMatch[1]?.length ?? 0) < 5) return null;
  }
  return null;
}

function withVersionContext(summary: string, version: string, locale: Locale): string {
  const normalized = summary.trim();
  if (!normalized) return m.site_changelog_release_fallback({ version }, { locale });
  if (
    normalized.toLowerCase().includes(version.toLowerCase()) ||
    normalized.includes("CompozyOS")
  ) {
    return truncateAtWord(normalized, 160);
  }
  return truncateAtWord(
    m.site_changelog_release_summary_with_version({ version, summary: normalized }, { locale }),
    160
  );
}

export function releaseSummary(
  body: string,
  fallbackName: string | null,
  version: string,
  locale: Locale = "en"
): string {
  const lines = stripLeadingReleaseHeading(body).split("\n");
  const releaseNotesIndex = lines.findIndex(line => /^###\s+Release Notes\s*$/i.test(line.trim()));
  const startIndex = Math.max(0, releaseNotesIndex + 1);
  const detailed = firstParagraph(lines, startIndex);
  if (detailed) {
    const headline =
      releaseNotesIndex >= 0 ? enclosingNoteHeadline(lines, startIndex, detailed.lineIndex) : null;
    const combined =
      headline && !detailed.text.toLowerCase().startsWith(headline.toLowerCase())
        ? `${headline}${TERMINAL_PUNCTUATION_PATTERN.test(headline) ? "" : "."} ${detailed.text}`
        : detailed.text;
    return withVersionContext(combined, version, locale);
  }

  const firstListItem = lines.find(line => /^[-*+]\s+/.test(line.trim()));
  if (firstListItem) {
    return withVersionContext(
      plainMarkdownText(firstListItem.replace(/^\s*[-*+]\s+/, "")),
      version,
      locale
    );
  }

  if (fallbackName && fallbackName !== version) {
    return withVersionContext(plainMarkdownText(fallbackName), version, locale);
  }
  return m.site_changelog_release_fallback({ version }, { locale });
}

export function stripLeadingReleaseHeading(body: string): string {
  return body.replace(/^\s*##\s+[^\n]+\n+/, "").trim();
}

function headingLabel(input: string): string {
  return plainMarkdownText(input)
    .replace(/^[^\p{L}\p{N}]+/u, "")
    .trim();
}

function slugifyHeading(input: string): string {
  const slug = headingLabel(input)
    .toLowerCase()
    .normalize("NFKD")
    .replace(/[\u0300-\u036f]/g, "")
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/^-+|-+$/g, "");
  return slug || "release-section";
}

function uniqueHeadingId(label: string, occurrences: Map<string, number>): string {
  const base = slugifyHeading(label);
  const occurrence = (occurrences.get(base) ?? 0) + 1;
  occurrences.set(base, occurrence);
  return occurrence === 1 ? base : `${base}-${occurrence}`;
}

export function extractReleaseHeadings(body: string): ChangelogHeading[] {
  const occurrences = new Map<string, number>();
  const headings: ChangelogHeading[] = [];

  for (const line of stripLeadingReleaseHeading(body).split("\n")) {
    const match = HEADING_PATTERN.exec(line.trim());
    if (!match) continue;
    const level = match[1]?.length ?? 0;
    if (level < 3 || level > 6) continue;
    const label = headingLabel(match[2] ?? "");
    headings.push({ id: uniqueHeadingId(label, occurrences), label, level });
  }

  return headings;
}

export function extractPullRequestNumbers(body: string): number[] {
  const numbers: number[] = [];
  const seen = new Set<number>();
  let fenced = false;

  for (const rawLine of body.split("\n")) {
    const line = rawLine.trim();
    if (/^(```|~~~)/.test(line)) {
      fenced = !fenced;
      continue;
    }
    if (fenced) continue;

    const prose = rawLine.replace(/`+[^`]*`+/g, "");
    for (const match of prose.matchAll(PULL_REQUEST_PATTERN)) {
      const number = Number(match[1]);
      if (!seen.has(number)) {
        seen.add(number);
        numbers.push(number);
      }
    }
  }

  return numbers;
}
