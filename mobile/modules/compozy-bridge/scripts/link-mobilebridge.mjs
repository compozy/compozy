#!/usr/bin/env node
// Copies the gomobile bindings built from sdk/mobilebridge into this module:
//   <source>/ios/Mobilebridge.xcframework -> ios/Frameworks/Mobilebridge.xcframework
//   <source>/android/mobilebridge.aar     -> android/libs/mobilebridge.aar
// and extracts the AAR's classes.jar to android/libs/mobilebridge-classes.jar (compile-only).
//
// <source> defaults to <repo>/sdk/mobilebridge/build (the mobilebridge CI job output).
// Set COMPOZY_MOBILEBRIDGE_DIR to use a downloaded CI artifact instead.
// `--platform ios|android` links one binding only (EAS builds one platform per job).
import { execFileSync } from "node:child_process";
import { cpSync, existsSync, mkdirSync, rmSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const moduleDir = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const repoRoot = resolve(moduleDir, "..", "..", "..");
const source = resolve(
  process.env.COMPOZY_MOBILEBRIDGE_DIR ?? join(repoRoot, "sdk", "mobilebridge", "build")
);

const flag = process.argv.indexOf("--platform");
const platform = flag >= 0 ? process.argv[flag + 1] : "all";
if (!["ios", "android", "all"].includes(platform)) {
  console.error(`unknown platform: ${platform}`);
  process.exit(2);
}
const linkIos = platform !== "android";
const linkAndroid = platform !== "ios";

const xcframework = join(source, "ios", "Mobilebridge.xcframework");
const aar = join(source, "android", "mobilebridge.aar");
const missing = [linkIos && xcframework, linkAndroid && aar].filter(
  path => path && !existsSync(path)
);
if (missing.length > 0) {
  console.error(`mobilebridge bindings not found:\n  ${missing.join("\n  ")}`);
  console.error(
    "Build them with the mobilebridge CI job, or set COMPOZY_MOBILEBRIDGE_DIR to its artifact."
  );
  process.exit(1);
}

if (linkIos) {
  const iosTarget = join(moduleDir, "ios", "Frameworks", "Mobilebridge.xcframework");
  rmSync(iosTarget, { recursive: true, force: true });
  mkdirSync(dirname(iosTarget), { recursive: true });
  cpSync(xcframework, iosTarget, { recursive: true });
}

if (linkAndroid) {
  const libs = join(moduleDir, "android", "libs");
  mkdirSync(libs, { recursive: true });
  cpSync(aar, join(libs, "mobilebridge.aar"));
  execFileSync("unzip", [
    "-o",
    "-q",
    "-j",
    join(libs, "mobilebridge.aar"),
    "classes.jar",
    "-d",
    libs,
  ]);
  cpSync(join(libs, "classes.jar"), join(libs, "mobilebridge-classes.jar"));
  rmSync(join(libs, "classes.jar"));
}

console.log(`Linked mobilebridge (${platform}) from ${source}`);
