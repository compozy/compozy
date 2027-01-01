import { KEYCHAIN_GROUP_METADATA, type MacKeychainSigning } from "./mac-keychain";

export type ReleaseArch = "arm64" | "x64";
export type ReleasePlatform = "linux" | "mac" | "win";
export type ReleaseChannel = "stable" | "beta";

export interface WindowsAzureSigning {
  readonly endpoint: string;
  readonly publisherName: string;
  readonly codeSigningAccountName: string;
  readonly certificateProfileName: string;
}

export interface ReleaseConfigInput {
  readonly windowsAzureSigning?: WindowsAzureSigning;
  readonly macKeychain?: MacKeychainSigning;
  readonly arch: ReleaseArch;
  readonly channel: ReleaseChannel;
  readonly notarize: boolean;
  readonly platform: ReleasePlatform;
  readonly version: string;
}

const strictSemver =
  /^\d+\.\d+\.\d+(?:-[0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*)?(?:\+[0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*)?$/u;

export function validateReleaseConfig(input: ReleaseConfigInput): void {
  if (!strictSemver.test(input.version)) {
    throw new Error("Release version must be strict unprefixed SemVer.");
  }
  if (input.channel !== "stable" && input.channel !== "beta") {
    throw new Error("Release channel must be stable or beta.");
  }
  if (input.platform !== "mac" && input.platform !== "linux" && input.platform !== "win") {
    throw new Error("Release platform must be mac, linux or win.");
  }
  if (input.arch !== "arm64" && input.arch !== "x64") {
    throw new Error("Release architecture must be arm64 or x64.");
  }
  if (input.platform !== "mac" && input.arch !== "x64") {
    throw new Error("Linux and Windows desktop releases support x64 only.");
  }
  if (input.windowsAzureSigning && input.platform !== "win") {
    throw new Error("Azure signing applies only to Windows releases.");
  }
  if (input.platform !== "mac" && input.notarize) {
    throw new Error("Notarization applies only to macOS releases.");
  }
  if (input.macKeychain && !input.notarize) {
    throw new Error("The keychain entitlement applies only to signed macOS releases.");
  }
}

export function buildReleaseConfig(input: ReleaseConfigInput): Record<string, unknown> {
  validateReleaseConfig(input);
  const signedMac = input.platform === "mac" && input.notarize;
  const feed = signedMac && input.channel === "stable" ? "desktop/mac" : "desktop";
  const target =
    input.platform === "mac"
      ? ["dmg", "zip"]
      : input.platform === "win"
        ? ["nsis"]
        : ["AppImage", "deb", "pacman"];
  const extraResources = [{ from: ".artifacts/native-apps", to: "native-apps" }];
  return {
    extends: "./electron-builder.yml",
    extraMetadata: {
      version: input.version,
      ...(input.macKeychain ? { [KEYCHAIN_GROUP_METADATA]: input.macKeychain.accessGroup } : {}),
    },
    publish: {
      provider: "generic",
      url: `https://raw.githubusercontent.com/compozy/compozy/channel-${input.channel}/${feed}/`,
    },
    ...(input.platform === "mac"
      ? {
          // Only the signed app can keep the Keychain key of its cookie store. Going back corrupts the store.
          ...(input.notarize ? { electronFuses: { enableCookieEncryption: true } } : {}),
          dmg: { sign: true },
          mac: {
            extraResources,
            // Preserve the vendor signature and Apple Events entitlement on every nested binary.
            signIgnore: "/Contents/Resources/native-apps/CuaDriver[.]app(/|$)",
            ...(signedMac ? { sign: "./scripts/sign-mac.cjs" } : {}),
            detectUpdateChannel: false,
            hardenedRuntime: true,
            // The helpers and the runtime keep the base entitlements of `entitlementsInherit`.
            ...(input.macKeychain
              ? {
                  entitlements: input.macKeychain.entitlements,
                  provisioningProfile: input.macKeychain.provisioningProfile,
                }
              : {}),
            notarize: input.notarize,
            target,
          },
        }
      : input.platform === "win"
        ? {
            win: {
              extraResources,
              artifactName: "CompozyOS-${version}-win-x64.${ext}",
              ...(input.windowsAzureSigning ? { azureSignOptions: input.windowsAzureSigning } : {}),
              detectUpdateChannel: false,
              target,
            },
          }
        : {
            linux: {
              extraResources,
              artifactName: "CompozyOS-${version}-linux-x64.${ext}",
              detectUpdateChannel: false,
              executableName: "compozyos",
              maintainer: "Compozy",
              syncDesktopName: true,
              target,
            },
          }),
  };
}

/** Signing credentials stay in the runner environment; only public signer metadata enters the package config. */
export function windowsAzureSigningFromEnvironment(
  environment: Readonly<Record<string, string | undefined>>
): WindowsAzureSigning | undefined {
  const fields = {
    endpoint: "AZURE_SIGNING_ENDPOINT",
    publisherName: "AZURE_PUBLISHER_NAME",
    codeSigningAccountName: "AZURE_CODE_SIGNING_ACCOUNT",
    certificateProfileName: "AZURE_CERTIFICATE_PROFILE",
  } as const;
  if (!Object.values(fields).some(name => environment[name]?.trim())) return undefined;
  const required = (name: string): string => {
    const value = environment[name]?.trim();
    if (!value) throw new Error(`Windows Azure signing requires ${name}.`);
    return value;
  };
  const values: WindowsAzureSigning = {
    endpoint: required(fields.endpoint),
    publisherName: required(fields.publisherName),
    codeSigningAccountName: required(fields.codeSigningAccountName),
    certificateProfileName: required(fields.certificateProfileName),
  };
  const endpoint = new URL(values.endpoint);
  if (endpoint.protocol !== "https:" || endpoint.username || endpoint.password) {
    throw new Error(
      "Windows Azure signing requires an HTTPS service endpoint without credentials."
    );
  }
  return values;
}
