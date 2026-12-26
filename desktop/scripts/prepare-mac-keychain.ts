import { spawnSync } from "node:child_process";
import { mkdir, readFile, writeFile } from "node:fs/promises";
import { join, resolve } from "node:path";

import { parse } from "yaml";

import {
  assertMacProvisioningProfile,
  keychainEntitlements,
  macKeychainIdentity,
  type MacKeychainSigning,
  type MacProvisioningProfile,
} from "../src/release/mac-keychain";

const desktopRoot = join(import.meta.dir, "..");

/** Returns null when the property list does not have the member. */
function plistMember(path: string, member: string, format: "json" | "raw"): string | null {
  const result = spawnSync("plutil", ["-extract", member, format, "-o", "-", path], {
    encoding: "utf8",
  });
  if (result.error) throw result.error;
  return result.status === 0 ? result.stdout.trim() : null;
}

function readProfile(profile: string, payload: string): MacProvisioningProfile {
  const decoded = spawnSync("security", ["cms", "-D", "-i", profile, "-o", payload], {
    encoding: "utf8",
  });
  if (decoded.error) throw decoded.error;
  if (decoded.status !== 0) {
    throw new Error("APPLE_PROVISIONING_PROFILE is not a provisioning profile in base64.");
  }
  return {
    teams: JSON.parse(plistMember(payload, "TeamIdentifier", "json") ?? "[]"),
    provisionsAllDevices: plistMember(payload, "ProvisionsAllDevices", "raw") === "true",
    expiresAt: plistMember(payload, "ExpirationDate", "raw") ?? "an unknown date",
    entitlements: JSON.parse(plistMember(payload, "Entitlements", "json") ?? "{}"),
  };
}

/**
 * Checks the profile of the environment and writes the files that sign the app with it. Without a
 * profile it returns undefined, and the app gets no keychain entitlement.
 */
export async function prepareMacKeychain(
  environment: Readonly<Record<string, string | undefined>>
): Promise<MacKeychainSigning | undefined> {
  const encoded = environment.APPLE_PROVISIONING_PROFILE?.trim();
  if (!encoded) return undefined;
  const builder = parse(await readFile(join(desktopRoot, "electron-builder.yml"), "utf8")) as {
    appId: string;
  };
  const identity = macKeychainIdentity(environment.APPLE_TEAM_ID, builder.appId);
  // Not in the desktop root: electron-builder signs with any profile that it finds there.
  const output = resolve(desktopRoot, ".artifacts", "mac-keychain");
  await mkdir(output, { recursive: true });
  const provisioningProfile = join(output, "embedded.provisionprofile");
  const entitlements = join(output, "entitlements.mac.plist");
  await writeFile(provisioningProfile, Buffer.from(encoded, "base64"));
  assertMacProvisioningProfile(
    readProfile(provisioningProfile, join(output, "profile.plist")),
    identity,
    new Date()
  );
  const base = await readFile(join(desktopRoot, "build", "entitlements.mac.plist"), "utf8");
  await writeFile(entitlements, keychainEntitlements(base, identity));
  return { accessGroup: identity.accessGroup, entitlements, provisioningProfile };
}
