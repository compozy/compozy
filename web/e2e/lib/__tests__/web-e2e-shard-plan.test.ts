// Suite: web E2E duration-weighted shard planner
// Invariant: the union of all 6 shards equals 100% of web/e2e/__tests__/*.spec.ts
// with zero duplicates and zero omissions; newly added specs without a recorded
// duration are placed automatically on the lightest shard; malformed shard specs
// fail loudly.
import path from "node:path";
import { fileURLToPath } from "node:url";

import { describe, expect, it } from "vitest";

import {
  DEFAULT_UNRECORDED_SPEC_SECONDS,
  WEB_E2E_SPEC_DURATIONS_SECONDS,
  discoverWebE2ESpecFiles,
  parseWebE2EShard,
  planWebE2EShards,
  selectWebE2EShardTestMatch,
} from "../web-e2e-shard-plan";

const e2eDir = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "../..");

describe("web E2E duration-weighted shard planner", () => {
  it("Should partition 100% of web/e2e/__tests__/*.spec.ts across 6 shards with zero duplicates and zero omissions", () => {
    const discovered = discoverWebE2ESpecFiles(e2eDir);
    expect(discovered.length).toBeGreaterThanOrEqual(50);

    const buckets = planWebE2EShards(discovered, 6);
    expect(buckets).toHaveLength(6);

    const assigned = buckets.flatMap(bucket => bucket.files);
    // Zero duplicates and zero omissions against the actual files on disk.
    expect(new Set(assigned).size).toBe(assigned.length);
    expect([...assigned].sort((a, b) => a.localeCompare(b))).toEqual(discovered);

    // Every shard is non-empty and tightly balanced (max/min <= 1.15).
    for (const bucket of buckets) {
      expect(bucket.files.length).toBeGreaterThan(0);
    }
    const estimates = buckets.map(bucket => bucket.estimatedSeconds);
    const minEstimate = Math.min(...estimates);
    const maxEstimate = Math.max(...estimates);
    expect(maxEstimate / minEstimate).toBeLessThanOrEqual(1.15);
  });

  it("Should match every discovered spec with exactly one shard testMatch pattern", () => {
    const discovered = discoverWebE2ESpecFiles(e2eDir);
    const matchersByShard = Array.from({ length: 6 }, (_, index) =>
      selectWebE2EShardTestMatch(e2eDir, { current: index + 1, total: 6 })
    );

    for (const file of discovered) {
      const matchingShards = matchersByShard
        .map((patterns, index) => (patterns.some(pattern => pattern.test(file)) ? index + 1 : null))
        .filter((shard): shard is number => shard !== null);
      expect(matchingShards, `${file} should match exactly one shard`).toHaveLength(1);
    }
  });

  it("Should assign an unrecorded new spec to the lightest shard using the default weight", () => {
    const synthetic = [
      "__tests__/heavy-a.spec.ts",
      "__tests__/heavy-b.spec.ts",
      "__tests__/brand-new-unrecorded.spec.ts",
    ];
    const buckets = planWebE2EShards(synthetic, 2, {
      "heavy-a.spec.ts": 120,
      "heavy-b.spec.ts": 80,
    });

    // heavy-a (120) -> shard 1, heavy-b (80) -> shard 2, brand-new (30) -> shard 2 (lightest).
    expect(buckets[0]).toEqual({
      shard: 1,
      files: ["__tests__/heavy-a.spec.ts"],
      estimatedSeconds: 120,
    });
    expect(buckets[1]).toEqual({
      shard: 2,
      files: ["__tests__/brand-new-unrecorded.spec.ts", "__tests__/heavy-b.spec.ts"],
      estimatedSeconds: 80 + DEFAULT_UNRECORDED_SPEC_SECONDS,
    });
  });

  it("Should keep shard planning deterministic regardless of input file order", () => {
    const discovered = discoverWebE2ESpecFiles(e2eDir);
    const forward = planWebE2EShards(discovered, 6);
    const reversed = planWebE2EShards([...discovered].reverse(), 6);
    expect(reversed).toEqual(forward);
  });

  it("Should record durations for every currently present spec file without stale entries", () => {
    const discovered = discoverWebE2ESpecFiles(e2eDir);
    const discoveredBases = new Set(discovered.map(file => path.posix.basename(file)));
    const unrecorded = discovered.filter(file => {
      const base = path.posix.basename(file);
      return !(base in WEB_E2E_SPEC_DURATIONS_SECONDS);
    });
    const stale = Object.keys(WEB_E2E_SPEC_DURATIONS_SECONDS).filter(
      base => !discoveredBases.has(base)
    );
    expect(unrecorded).toEqual([]);
    expect(stale).toEqual([]);
  });

  it("Should reject malformed or out-of-range shard specifications", () => {
    expect(parseWebE2EShard(undefined)).toBeNull();
    expect(parseWebE2EShard("  ")).toBeNull();
    expect(parseWebE2EShard("2/6")).toEqual({ current: 2, total: 6 });
    expect(() => parseWebE2EShard("0/6")).toThrow();
    expect(() => parseWebE2EShard("7/6")).toThrow();
    expect(() => parseWebE2EShard("abc")).toThrow();
  });
});
