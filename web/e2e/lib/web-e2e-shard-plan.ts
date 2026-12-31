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
 * Recorded per-spec wall durations (seconds): the mean of CI runs `52874013986` (main) and
 * `52876235297`. A spec file runs on one shard, so one file must stay well below the mean shard.
 */
export const WEB_E2E_SPEC_DURATIONS_SECONDS: Readonly<Record<string, number>> = {
  "storybook-provider-proxy.spec.ts": 570, // Estimate: 450 from the recorded loads, 120 for the quota notice.
  "storybook-provider-usage.spec.ts": 500, // Estimate from the recorded loads until CI records the split file.
  "integrated-browser.spec.ts": 468,
  "remote-computers.spec.ts": 338,
  "session-hardening.spec.ts": 370, // 324 recorded, plus an estimate for the quota wait journey.
  "session-panels.spec.ts": 311,
  "storybook-web.spec.ts": 308,
  "marketplace.spec.ts": 216,
  "sessions-board.spec.ts": 165,
  "attention.spec.ts": 154,
  "worktrees.spec.ts": 136,
  "terminal.spec.ts": 132,
  "settings.spec.ts": 130,
  "profiles.spec.ts": 129,
  "loop-run.spec.ts": 120,
  "agents.spec.ts": 113,
  "terminal-agent.spec.ts": 111,
  "subagents.spec.ts": 104,
  "loops.spec.ts": 101,
  "os-shell-desktops-peers.spec.ts": 101,
  "session-messages.spec.ts": 98,
  "os-shell-navigation.spec.ts": 91,
  "agent-messages.spec.ts": 87,
  "session-move-to-computer.spec.ts": 85,
  "case-tracking.spec.ts": 79,
  "os-shell-palette-menubar.spec.ts": 75,
  "os-shell-workspaces-rail.spec.ts": 72,
  "os-shell-splits.spec.ts": 67,
  "session-subagents-navigation.spec.ts": 64,
  "dashboard.spec.ts": 61,
  "os-shell-tabs.spec.ts": 61,
  "language.spec.ts": 60,
  "session-derive.spec.ts": 58,
  "triggers-hardening.spec.ts": 54,
  "vault.spec.ts": 54,
  "files-explorer.spec.ts": 52,
  "workspace-setup.spec.ts": 52,
  "unified-tool-calls.spec.ts": 50,
  "jobs-hardening.spec.ts": 49,
  "session-provider-override.spec.ts": 49,
  "extensions.spec.ts": 44,
  "transcript-components.spec.ts": 40,
  "automation.spec.ts": 37,
  "session-changes.spec.ts": 33,
  "provider-usage.spec.ts": 32,
  "session-clarify.spec.ts": 32,
  "language-perf.spec.ts": DEFAULT_UNRECORDED_SPEC_SECONDS, // Its own lane.
  "session-processes.spec.ts": 30,
  "session-pull-request-chip.spec.ts": 28,
  "automations-detail.spec.ts": 27,
  "skill-sources.spec.ts": 27,
  "automations-editor.spec.ts": 26,
  "settings-hardening.spec.ts": 26,
  "credential-dock.spec.ts": 21,
  "builtin-extension-removal.spec.ts": 20,
  "session-bulk-actions.spec.ts": 20,
  "session-transcript-whitespace.spec.ts": 20,
  "tool-approval-grants.spec.ts": 20,
  "automations-listing.spec.ts": 19,
  "session-onboarding.spec.ts": 18,
  "session-composer-voice-dictation.spec.ts": 14,
  "storybook-ui.spec.ts": 10,
  "settings-transport.spec.ts": 7,
  "agent-categories.spec.ts": 6,
  "harness-smoke.spec.ts": 4,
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
