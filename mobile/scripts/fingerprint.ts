/**
 * Computes the native fingerprint of the mobile app per platform.
 *
 * The runtime version of every build is this fingerprint (app.config.ts). A
 * change means that the native code of the app changes. Remote updates are off, so
 * every fix needs a new store build, also when the fingerprint stays the same.
 *
 * Usage:
 *   bun scripts/fingerprint.ts                      print the hashes as JSON
 *   bun scripts/fingerprint.ts --out <file>         write the hashes to a file
 *   bun scripts/fingerprint.ts --compare <file>     compare with a saved result
 */
import { readFileSync, writeFileSync } from "node:fs";
import { fileURLToPath } from "node:url";

import { createFingerprintAsync } from "@expo/fingerprint";

const PLATFORMS = ["ios", "android"] as const;
type Platform = (typeof PLATFORMS)[number];
type FingerprintResult = Record<Platform, string>;

const projectRoot = fileURLToPath(new URL("../", import.meta.url));

async function computeFingerprints(): Promise<FingerprintResult> {
  const result = {} as FingerprintResult;
  for (const platform of PLATFORMS) {
    const fingerprint = await createFingerprintAsync(projectRoot, { platforms: [platform] });
    result[platform] = fingerprint.hash;
  }
  return result;
}

function flagValue(args: string[], flag: string): string | undefined {
  const index = args.indexOf(flag);
  return index === -1 ? undefined : args[index + 1];
}

async function main(): Promise<void> {
  const args = process.argv.slice(2);
  const current = await computeFingerprints();
  const outFile = flagValue(args, "--out");
  const compareFile = flagValue(args, "--compare");

  if (outFile) {
    writeFileSync(outFile, `${JSON.stringify(current, null, 2)}\n`);
  }
  if (!compareFile) {
    console.log(JSON.stringify(current, null, 2));
    return;
  }

  const base = JSON.parse(readFileSync(compareFile, "utf8")) as FingerprintResult;
  const changed = PLATFORMS.filter(platform => base[platform] !== current[platform]);
  const lines = PLATFORMS.map(
    platform =>
      `| ${platform} | \`${base[platform]}\` | \`${current[platform]}\` | ${changed.includes(platform) ? "changed" : "same"} |`
  );
  const verdict =
    changed.length === 0
      ? "No native change. The app still needs a new store build to get this commit."
      : `Native change on ${changed.join(" and ")}. The app needs a new store build to get this commit.`;
  console.log(
    [
      "### Mobile native fingerprint",
      "",
      verdict,
      "",
      "| Platform | Base | Head | Result |",
      "| --- | --- | --- | --- |",
      ...lines,
    ].join("\n")
  );
}

await main();
