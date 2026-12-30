import { readdirSync } from "node:fs";
import path from "node:path";

export interface WebE2EShardSpec {
  readonly current: number;
  readonly total: number;
}

export interface WebE2EShardBucket {
  readonly shard: number;
  readonly files: string[];
  readonly estimatedSeconds: number;
}

/**
 * Fallback estimate for any newly added spec file that does not yet have a
 * recorded CI duration. New specs are still discovered from disk and placed
 * onto the lightest shard automatically so no spec can be silently omitted.
 */
export const DEFAULT_UNRECORDED_SPEC_SECONDS = 30;

/**
 * Recorded per-spec wall durations (seconds) from CI run `49660252902`
 * (adjusted for the `os-shell.spec.ts` 6-way split, `#2317` Storybook
 * consolidation, and pyramid cleanups).
 */
export const WEB_E2E_SPEC_DURATIONS_SECONDS: Readonly<Record<string, number>> = {
  "marketplace.spec.ts": 180,
  "settings.spec.ts": 178,
  "profiles.spec.ts": 174,
  "worktrees.spec.ts": 166,
  "attention.spec.ts": 165,
  "remote-computers.spec.ts": 160,
  "terminal.spec.ts": 155,
  "loop-run.spec.ts": 142,
  "session-hardening.spec.ts": 122,
  "loops.spec.ts": 116,
  "terminal-agent.spec.ts": 101,
  "subagents.spec.ts": 92,
  "storybook-web.spec.ts": 88,
  "os-shell-navigation.spec.ts": 85,
  "os-shell-palette-menubar.spec.ts": 85,
  "os-shell-tabs.spec.ts": 85,
  "agents.spec.ts": 80,
  "os-shell-desktops-peers.spec.ts": 78,
  "os-shell-splits.spec.ts": 78,
  "session-messages.spec.ts": 74,
  "session-panels.spec.ts": 68,
  "dashboard.spec.ts": 64,
  "triggers-hardening.spec.ts": 64,
  "os-shell-workspaces-rail.spec.ts": 62,
  "session-move-to-computer.spec.ts": 62,
  "files-explorer.spec.ts": 57,
  "session-derive.spec.ts": 56,
  "session-subagents-navigation.spec.ts": 56,
  "extensions.spec.ts": 54,
  "jobs-hardening.spec.ts": 52,
  "transcript-components.spec.ts": 47,
  // Estimate until the nightly lane measures it.
  "case-tracking.spec.ts": 45,
  "vault.spec.ts": 45, // 13 recorded, plus an estimate for the 1Password journey.
  "sessions-board.spec.ts": 41,
  "session-provider-override.spec.ts": 37,
  "session-clarify.spec.ts": 33,
  "automations-editor.spec.ts": 32,
  "credential-dock.spec.ts": 30, // Estimate: one journey in two windows.
  // Use the default weight until CI records the language journeys.
  "language.spec.ts": DEFAULT_UNRECORDED_SPEC_SECONDS,
  "language-perf.spec.ts": DEFAULT_UNRECORDED_SPEC_SECONDS,
  "unified-tool-calls.spec.ts": DEFAULT_UNRECORDED_SPEC_SECONDS,
  // Estimate until the read-aloud journey is measured in CI.
  "session-read-aloud.spec.ts": DEFAULT_UNRECORDED_SPEC_SECONDS,
  "builtin-extension-removal.spec.ts": 29,
  "session-changes.spec.ts": 29,
  "workspace-setup.spec.ts": 29,
  "automations-detail.spec.ts": 27,
  "skill-sources.spec.ts": 24,
  "automations-listing.spec.ts": 23,
  "provider-usage.spec.ts": 22,
  "session-processes.spec.ts": 22,
  "session-pull-request-chip.spec.ts": 21,
  "settings-hardening.spec.ts": 21,
  "session-composer-voice-dictation.spec.ts": 16,
  "automation.spec.ts": 15,
  "session-onboarding.spec.ts": 14,
  "session-bulk-actions.spec.ts": 12,
  "tool-approval-grants.spec.ts": 11,
  "integrated-browser.spec.ts": 300, // Estimate: eleven journeys with Chromium, one restart.
  "session-transcript-whitespace.spec.ts": 8,
  "storybook-ui.spec.ts": 8,
  "agent-categories.spec.ts": 7,
  "harness-smoke.spec.ts": 7,
  "settings-transport.spec.ts": 6,
  "os-shell-perf.spec.ts": 1,
};

/**
 * Parses `COMPOZY_E2E_WEB_SHARD` (e.g. `"2/6"`). Malformed values fail loudly
 * instead of silently running the entire suite on every shard job.
 */
export function parseWebE2EShard(raw: string | undefined): WebE2EShardSpec | null {
  if (!raw?.trim()) {
    return null;
  }
  const match = /^([1-9]\d*)\/([1-9]\d*)$/.exec(raw.trim());
  if (!match) {
    throw new Error(`COMPOZY_E2E_WEB_SHARD must look like "1/6", received ${JSON.stringify(raw)}`);
  }
  const current = Number(match[1]);
  const total = Number(match[2]);
  if (current > total) {
    throw new Error(`COMPOZY_E2E_WEB_SHARD shard ${current} exceeds total ${total}`);
  }
  return { current, total };
}

/** Recursively discovers every `*.spec.ts` under `e2eDir` as sorted POSIX relative paths. */
export function discoverWebE2ESpecFiles(e2eDir: string): string[] {
  const discovered: string[] = [];
  const walk = (dir: string, prefix: string): void => {
    const entries = readdirSync(dir, { withFileTypes: true }).sort((left, right) =>
      left.name.localeCompare(right.name)
    );
    for (const entry of entries) {
      const relative = prefix ? `${prefix}/${entry.name}` : entry.name;
      if (entry.isDirectory()) {
        walk(path.join(dir, entry.name), relative);
      } else if (entry.isFile() && entry.name.endsWith(".spec.ts")) {
        discovered.push(relative);
      }
    }
  };
  walk(e2eDir, "");
  return discovered.sort((left, right) => left.localeCompare(right));
}

function durationForSpec(
  relativePath: string,
  durations: Readonly<Record<string, number>>
): number {
  const normalized = relativePath.replaceAll("\\", "/");
  const basename = path.posix.basename(normalized);
  const recorded = durations[normalized] ?? durations[basename];
  if (typeof recorded === "number" && Number.isFinite(recorded) && recorded >= 0) {
    return recorded;
  }
  return DEFAULT_UNRECORDED_SPEC_SECONDS;
}

/**
 * Deterministic Longest-Processing-Time-First (LPT) greedy shard planner.
 * Every input spec is assigned to exactly one shard (`1..totalShards`), with
 * unrecorded specs placed onto the lightest shard using the default weight.
 */
export function planWebE2EShards(
  specFiles: readonly string[],
  totalShards: number,
  durations: Readonly<Record<string, number>> = WEB_E2E_SPEC_DURATIONS_SECONDS
): WebE2EShardBucket[] {
  if (!Number.isInteger(totalShards) || totalShards < 1) {
    throw new Error(`totalShards must be a positive integer, received ${String(totalShards)}`);
  }
  const uniqueFiles = Array.from(new Set(specFiles.map(file => file.replaceAll("\\", "/"))));
  const weighted = uniqueFiles
    .map(file => ({ file, weight: durationForSpec(file, durations) }))
    .sort((left, right) => right.weight - left.weight || left.file.localeCompare(right.file));

  const buckets: Array<{ shard: number; files: string[]; estimatedSeconds: number }> = Array.from(
    { length: totalShards },
    (_, index) => ({ shard: index + 1, files: [], estimatedSeconds: 0 })
  );

  for (const item of weighted) {
    let target = buckets[0]!;
    for (let index = 1; index < buckets.length; index += 1) {
      const candidate = buckets[index]!;
      if (
        candidate.estimatedSeconds < target.estimatedSeconds ||
        (candidate.estimatedSeconds === target.estimatedSeconds &&
          candidate.files.length < target.files.length)
      ) {
        target = candidate;
      }
    }
    target.files.push(item.file);
    target.estimatedSeconds += item.weight;
  }

  for (const bucket of buckets) {
    bucket.files.sort((left, right) => left.localeCompare(right));
  }
  return buckets;
}

function escapeRegExp(value: string): string {
  return value.replace(/[.*+?^${}()|[\]\\]/gu, "\\$&");
}

/** Returns exact `testMatch` patterns selecting only the specs assigned to `shard`. */
export function selectWebE2EShardTestMatch(
  e2eDir: string,
  shard: WebE2EShardSpec,
  durations: Readonly<Record<string, number>> = WEB_E2E_SPEC_DURATIONS_SECONDS
): RegExp[] {
  const files = discoverWebE2ESpecFiles(e2eDir);
  const bucket = planWebE2EShards(files, shard.total, durations)[shard.current - 1];
  if (!bucket || bucket.files.length === 0) {
    return [/(?!)/u];
  }
  return bucket.files.map(
    relativePath =>
      new RegExp(`(^|[\\\\/])${escapeRegExp(relativePath).replaceAll("/", "[\\\\/]")}$`, "u")
  );
}
