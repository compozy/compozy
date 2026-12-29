/** The member of the packaged package.json that names the keychain group of a signed Mac app. */
export const KEYCHAIN_GROUP_METADATA = "deviceKeyKeychainGroup";

/** The names that Apple gives one Mac app of one team. */
export interface MacKeychainIdentity {
  readonly teamId: string;
  readonly applicationId: string;
  readonly accessGroup: string;
}

/** A keychain group and the two files that authorize it. macOS stops an app that has only one of them. */
export interface MacKeychainSigning {
  readonly accessGroup: string;
  readonly entitlements: string;
  readonly provisioningProfile: string;
}

/** The payload of a provisioning profile. Apple TN3125 describes the members. */
export interface MacProvisioningProfile {
  readonly teams: unknown;
  readonly provisionsAllDevices: boolean;
  readonly expiresAt: string;
  readonly entitlements: Readonly<Record<string, unknown>>;
}

export function macKeychainIdentity(
  teamId: string | undefined,
  bundleId: string
): MacKeychainIdentity {
  const team = teamId?.trim() ?? "";
  if (!/^[A-Z0-9]{10}$/u.test(team)) {
    throw new Error("The macOS provisioning profile requires a 10-character APPLE_TEAM_ID.");
  }
  const applicationId = `${team}.${bundleId}`;
  return { teamId: team, applicationId, accessGroup: `${applicationId}.webauthn` };
}

function includes(list: unknown, value: string): boolean {
  return Array.isArray(list) && list.includes(value);
}

/** A profile normally authorizes each group of its team with `<team>.*`. */
function authorizesGroup(groups: unknown, group: string): boolean {
  return (
    Array.isArray(groups) &&
    groups.some(
      item =>
        item === group ||
        (typeof item === "string" && item.endsWith("*") && group.startsWith(item.slice(0, -1)))
    )
  );
}

function profileProblem(
  { teams, provisionsAllDevices, expiresAt, entitlements }: MacProvisioningProfile,
  { teamId, applicationId, accessGroup }: MacKeychainIdentity,
  now: Date
): string | null {
  if (!includes(teams, teamId)) return `does not belong to the team ${teamId}`;
  const profileApp = entitlements["com.apple.application-identifier"];
  if (profileApp !== applicationId) {
    return `is for the app ${String(profileApp)}, not for ${applicationId}`;
  }
  if (!authorizesGroup(entitlements["keychain-access-groups"], accessGroup)) {
    return `does not authorize the keychain access group ${accessGroup}`;
  }
  if (!provisionsAllDevices) return "is not a Developer ID profile, so other Macs cannot use it";
  if (!(Date.parse(expiresAt) > now.getTime())) return `expired on ${expiresAt}`;
  return null;
}

/** Fails before the signature, because macOS reports a wrong profile only when it stops the app. */
export function assertMacProvisioningProfile(
  profile: MacProvisioningProfile,
  identity: MacKeychainIdentity,
  now: Date
): void {
  const problem = profileProblem(profile, identity, now);
  if (problem) throw new Error(`The macOS provisioning profile ${problem}.`);
}

/** The base entitlements with the three that the profile authorizes. Only the main app gets them. */
export function keychainEntitlements(
  base: string,
  { teamId, applicationId, accessGroup }: MacKeychainIdentity
): string {
  const end = base.lastIndexOf("</dict>");
  if (end === -1) throw new Error("The base macOS entitlements are not a property list.");
  const added = `  <key>com.apple.application-identifier</key>
    <string>${applicationId}</string>
    <key>com.apple.developer.team-identifier</key>
    <string>${teamId}</string>
    <key>keychain-access-groups</key>
    <array>
      <string>${accessGroup}</string>
    </array>
  `;
  return base.slice(0, end) + added + base.slice(end);
}
