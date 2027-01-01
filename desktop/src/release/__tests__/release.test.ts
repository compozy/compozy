import { createHash } from "node:crypto";
import { mkdir, mkdtemp, readFile, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { createRequire } from "node:module";
import type { SignOptions } from "@electron/osx-sign";
import { parse as parseYAML } from "yaml";

import { describe, expect, it, vi } from "vitest";

import packageMetadata from "../../../package.json";
import { driverArchive } from "../../native-apps/archives";
import { driverPath, packagedDriver } from "../../native-apps/driver";
import { verifyMacPackage } from "../../native-apps/mac-package";
import {
  assertMacProvisioningProfile,
  keychainEntitlements,
  macKeychainIdentity,
} from "../mac-keychain";
import { assertMacZipSymlinks, parseZipInfoLongListing, requiredMacZipSymlinks } from "../mac-zip";
import { appleIDNotaryArguments } from "../notary-auth";
import {
  mergeMacUpdateManifests,
  parseUpdateManifest,
  refreshUpdateManifestFileIntegrity,
  rewriteUpdateManifestURLs,
  selectUpdateManifestFiles,
} from "../mac-manifest";
import {
  buildReleaseConfig,
  validateReleaseConfig,
  windowsAzureSigningFromEnvironment,
} from "../release-config";
import { parseBooleanFlag, parseReleaseScriptFlags } from "../release-script-flags";
import { resolveDesktopBuildChannel } from "../build-channel";

// Invariant: release policy emits only the signed, architecture-complete beta inventory.
// Owner: desktop release policy. Canonical suite: release.test.ts.
describe("desktop release policy", () => {
  it("UT-027 requires a pinned and signed Mac driver with notices and no optional tools", async () => {
    const dir = await mkdtemp(join(tmpdir(), "mac-driver-"));
    try {
      const pin = driverArchive("darwin", "arm64");
      expect(pin.sha256).toBe("d4883304525f52c88004ff75c900b687dd32fea55a570285c52da6aba5d9c53e");
      expect(driverArchive("darwin", "x64").sha256).toBe(
        "887fa9c1f1866f2818e52838d18e544b82eaad59723c12532689e3dc5ceba17f"
      );
      const executable = driverPath(dir, "darwin");
      await mkdir(join(dir, "CuaDriver.app", "Contents", "MacOS"), { recursive: true });
      await writeFile(executable, "driver");
      await writeFile(join(dir, "input-detector"), "detector");
      await writeFile(join(dir, "LICENSE"), "license");
      const notices = join(dir, "THIRD_PARTY_NOTICES.md");
      await writeFile(notices, "notices");
      const receipt = {
        archive: pin.url,
        archive_sha256: pin.sha256,
        extracted_sha256: createHash("sha256").update("driver").digest("hex"),
      };
      await writeFile(join(dir, "driver.json"), JSON.stringify(receipt));
      const verify = vi.fn().mockRejectedValueOnce(new Error("invalid_signature"));
      const inspect = () => verifyMacPackage(dir, "arm64", verify);
      await expect(inspect()).rejects.toThrow("invalid_signature");
      expect(verify).toHaveBeenCalledWith(
        "/usr/bin/codesign",
        ["--verify", "--deep", "--strict", join(dir, "CuaDriver.app")],
        expect.any(Object)
      );
      await inspect();
      await writeFile(executable, "changed");
      await expect(inspect()).rejects.toThrow("invalid_driver_receipt");
      await writeFile(notices, "");
      await expect(inspect()).rejects.toThrow("missing_driver_notices");
      await writeFile(join(dir, "cua-perception"), "extension");
      await expect(inspect()).rejects.toThrow("invalid_driver_inventory");
      const launch = packagedDriver(dir, "private", "manifest");
      expect(launch.args[0]).toBe("serve");
      expect(launch.env).toMatchObject({
        CUA_DRIVER_RS_TELEMETRY_ENABLED: "false",
        CUA_DRIVER_RS_UPDATE_CHECK: "false",
        CUA_DRIVER_CAPABILITY_MANIFEST_APPROVED: "1",
      });
    } finally {
      await rm(dir, { recursive: true, force: true });
    }
  });

  it("Should bind packaged builds to the explicit release channel", () => {
    expect(resolveDesktopBuildChannel("stable")).toBe("stable");
    expect(resolveDesktopBuildChannel("beta")).toBe("beta");
    expect(resolveDesktopBuildChannel(undefined)).toBe("development");
    expect(() => resolveDesktopBuildChannel("nightly")).toThrow("COMPOZY_RELEASE_CHANNEL");
  });

  it("Should produce per-architecture builder targets and the raw beta channel", () => {
    expect(
      buildReleaseConfig({
        arch: "arm64",
        channel: "beta",
        notarize: true,
        platform: "mac",
        version: "1.2.0-beta.1",
      })
    ).toMatchObject({
      dmg: { sign: true },
      extraMetadata: { version: "1.2.0-beta.1" },
      mac: { detectUpdateChannel: false, notarize: true, target: ["dmg", "zip"] },
      publish: {
        provider: "generic",
        url: "https://raw.githubusercontent.com/compozy/compozy/channel-beta/desktop/",
      },
    });
  });

  it("Should isolate the signed stable Mac feed and preserve the other feeds", () => {
    const base = { arch: "x64", channel: "stable", version: "1.2.0" } as const;
    const stable = "https://raw.githubusercontent.com/compozy/compozy/channel-stable/desktop/";
    const signed = buildReleaseConfig({ ...base, platform: "mac", notarize: true });
    expect(signed).toMatchObject({
      mac: { sign: "./scripts/sign-mac.cjs" },
      publish: { provider: "generic", url: `${stable}mac/` },
    });
    for (const platform of ["mac", "win", "linux"] as const) {
      const other = buildReleaseConfig({ ...base, platform, notarize: false });
      expect(other).toMatchObject({ publish: { provider: "generic", url: stable } });
      expect(other).not.toHaveProperty("mac.sign");
    }
  });

  it("Should change only the outer requirement and retain the profile and per-file entitlements", () => {
    const { bridgeOptions } = createRequire(import.meta.url)("../../../scripts/sign-mac.cjs") as {
      bridgeOptions(
        options: SignOptions
      ): Required<Pick<SignOptions, "optionsForFile">> & SignOptions;
    };
    const app = "/out/CompozyOS.app";
    const options = bridgeOptions({
      app,
      identity: "signer",
      provisioningProfile: "app.provisionprofile",
      optionsForFile: file => ({
        hardenedRuntime: true,
        entitlements: file === app ? "app.plist" : "inherit.plist",
      }),
    });
    expect(options.identity).toBe("signer");
    expect(options.provisioningProfile).toBe("app.provisionprofile");
    expect(options.optionsForFile(app)).toEqual({
      hardenedRuntime: true,
      entitlements: "app.plist",
      requirements:
        '=designated => identifier "com.compozy.os" and anchor apple generic' +
        " and certificate 1[field.1.2.840.113635.100.6.2.6]" +
        " and certificate leaf[field.1.2.840.113635.100.6.1.13]" +
        ' and (certificate leaf[subject.OU] = "B652LX5VLB" or certificate leaf[subject.OU] = "2TRP2P2Q2A")',
    });
    for (const path of [
      "Frameworks/CompozyOS Helper.app",
      "Frameworks/Squirrel.framework",
      "Resources/runtime/compozy",
    ]) {
      expect(options.optionsForFile(`${app}/Contents/${path}`)).toEqual({
        hardenedRuntime: true,
        entitlements: "inherit.plist",
      });
    }
  });

  // Invariant: the cookie store changes one way, so only a build that keeps its signature encrypts it.
  // Owner: release configuration. Canonical suite: release.test.ts.
  it("Should encrypt cookies only in the signed macOS release", () => {
    const base = { arch: "x64", channel: "stable", version: "1.2.0" } as const;
    expect(buildReleaseConfig({ ...base, platform: "mac", notarize: true })).toMatchObject({
      electronFuses: { enableCookieEncryption: true },
    });
    for (const platform of ["mac", "win", "linux"] as const) {
      expect(buildReleaseConfig({ ...base, platform, notarize: false })).not.toHaveProperty(
        "electronFuses"
      );
    }
  });

  // Invariant: the keychain entitlement, its profile and the app setting ship together or not at all (UT-016).
  // Owner: release configuration. Canonical suite: release.test.ts.
  it("Should sign with the keychain entitlement and its profile together or with none", () => {
    const base = { arch: "arm64", channel: "stable", version: "1.2.0" } as const;
    const macKeychain = {
      accessGroup: "TEAM123456.com.compozy.os.webauthn",
      entitlements: "/signing/entitlements.mac.plist",
      provisioningProfile: "/signing/embedded.provisionprofile",
    };
    const signed = buildReleaseConfig({ ...base, platform: "mac", notarize: true, macKeychain });
    expect(signed).toMatchObject({
      extraMetadata: { version: "1.2.0", deviceKeyKeychainGroup: macKeychain.accessGroup },
      mac: {
        entitlements: macKeychain.entitlements,
        provisioningProfile: macKeychain.provisioningProfile,
      },
    });
    expect(signed).not.toHaveProperty("mac.entitlementsInherit");

    const plain = buildReleaseConfig({ ...base, platform: "mac", notarize: true });
    expect(plain).toHaveProperty("extraMetadata", { version: "1.2.0" });
    expect(plain).not.toHaveProperty("mac.entitlements");
    expect(plain).not.toHaveProperty("mac.provisioningProfile");

    for (const platform of ["mac", "win", "linux"] as const) {
      expect(() =>
        buildReleaseConfig({ ...base, arch: "x64", platform, notarize: false, macKeychain })
      ).toThrow("only to signed macOS releases");
    }
  });

  it("Should refuse a provisioning profile that macOS would refuse", () => {
    const identity = macKeychainIdentity("TEAM123456", "com.compozy.os");
    const now = new Date("2026-12-26T00:00:00Z");
    const entitlements = {
      "com.apple.application-identifier": "TEAM123456.com.compozy.os",
      "keychain-access-groups": ["TEAM123456.*"],
    };
    const profile = {
      teams: ["TEAM123456"],
      provisionsAllDevices: true,
      expiresAt: "2044-12-26T00:00:00Z",
      entitlements,
    };
    const check = (change: Partial<typeof profile> | { entitlements: Record<string, unknown> }) =>
      assertMacProvisioningProfile({ ...profile, ...change }, identity, now);

    expect(() => check({})).not.toThrow();
    expect(() =>
      check({
        entitlements: { ...entitlements, "keychain-access-groups": [identity.accessGroup] },
      })
    ).not.toThrow();
    expect(() => check({ teams: ["OTHER12345"] })).toThrow("the team TEAM123456");
    expect(() =>
      check({
        entitlements: {
          ...entitlements,
          "com.apple.application-identifier": "TEAM123456.com.compozy.other",
        },
      })
    ).toThrow("is for the app TEAM123456.com.compozy.other, not for TEAM123456.com.compozy.os");
    expect(() =>
      check({ entitlements: { ...entitlements, "keychain-access-groups": ["OTHER12345.*"] } })
    ).toThrow("the keychain access group TEAM123456.com.compozy.os.webauthn");
    expect(() => check({ provisionsAllDevices: false })).toThrow("not a Developer ID profile");
    expect(() => check({ expiresAt: "2026-12-25T00:00:00Z" })).toThrow(
      "expired on 2026-12-25T00:00:00Z"
    );
    expect(() => check({ expiresAt: "an unknown date" })).toThrow("expired on an unknown date");
    expect(() => macKeychainIdentity(undefined, "com.compozy.os")).toThrow("APPLE_TEAM_ID");
  });

  it("Should add only the keychain identity to the base entitlements", async () => {
    const base = await readFile(
      join(import.meta.dirname, "../../../build/entitlements.mac.plist"),
      "utf8"
    );
    const identity = macKeychainIdentity("TEAM123456", "com.compozy.os");
    const keys = (plist: string) =>
      [...plist.matchAll(/<key>([^<]+)<\/key>/gu)].map(match => match[1]);

    const signed = keychainEntitlements(base, identity);

    expect(keys(signed)).toEqual([
      ...keys(base),
      "com.apple.application-identifier",
      "com.apple.developer.team-identifier",
      "keychain-access-groups",
    ]);
    expect(signed).toContain("<string>TEAM123456.com.compozy.os</string>");
    expect(signed).toContain("<string>TEAM123456.com.compozy.os.webauthn</string>");
    expect(() => keychainEntitlements("", identity)).toThrow("not a property list");
  });

  it("Should publish an NSIS installer on the same update channel as the Windows app", () => {
    expect(
      buildReleaseConfig({
        arch: "x64",
        platform: "win",
        channel: "beta",
        notarize: false,
        version: "1.2.0-beta.1",
      })
    ).toMatchObject({
      win: {
        target: ["nsis"],
        detectUpdateChannel: false,
        artifactName: "CompozyOS-${version}-win-x64.${ext}",
      },
      publish: { url: "https://raw.githubusercontent.com/compozy/compozy/channel-beta/desktop/" },
    });
    const source =
      "version: 1.2.0-beta.1\nfiles:\n  - url: CompozyOS-1.2.0-beta.1-win-x64.exe\n    sha512: windows\n    size: 10\nreleaseDate: '2026-11-04T00:00:00Z'\n";
    expect(
      parseUpdateManifest(
        rewriteUpdateManifestURLs(
          selectUpdateManifestFiles(source, ["-win-x64.exe"]),
          "https://github.com/compozy/compozy/releases/download/v1.2.0-beta.1"
        )
      ).files
    ).toEqual([
      {
        url: "https://github.com/compozy/compozy/releases/download/v1.2.0-beta.1/CompozyOS-1.2.0-beta.1-win-x64.exe",
        sha512: "windows",
        size: 10,
      },
    ]);
  });

  // Invariant: release packaging pins the Azure publisher without persisting authentication credentials.
  // Owner: release configuration. Canonical suite: release.test.ts.
  it("Should reuse Azure signing metadata without embedding runner credentials", () => {
    const environment = {
      AZURE_SIGNING_ENDPOINT: "https://wus2.codesigning.azure.net/",
      AZURE_PUBLISHER_NAME: "Example Company",
      AZURE_CODE_SIGNING_ACCOUNT: "example-account",
      AZURE_CERTIFICATE_PROFILE: "public-profile",
      AZURE_CLIENT_SECRET: "must-stay-in-the-runner",
    };
    const signing = windowsAzureSigningFromEnvironment(environment);
    if (!signing) throw new Error("Expected the complete Azure signing configuration.");
    expect(signing).toEqual({
      endpoint: environment.AZURE_SIGNING_ENDPOINT,
      publisherName: environment.AZURE_PUBLISHER_NAME,
      codeSigningAccountName: environment.AZURE_CODE_SIGNING_ACCOUNT,
      certificateProfileName: environment.AZURE_CERTIFICATE_PROFILE,
    });
    const config = buildReleaseConfig({
      arch: "x64",
      platform: "win",
      channel: "stable",
      notarize: false,
      version: "1.2.0",
      windowsAzureSigning: signing,
    });
    expect(config).toMatchObject({ win: { azureSignOptions: signing } });
    expect(JSON.stringify(config)).not.toContain(environment.AZURE_CLIENT_SECRET);
    expect(windowsAzureSigningFromEnvironment({})).toBeUndefined();
    expect(() =>
      windowsAzureSigningFromEnvironment({ ...environment, AZURE_PUBLISHER_NAME: "" })
    ).toThrow("AZURE_PUBLISHER_NAME");
    expect(() =>
      windowsAzureSigningFromEnvironment({
        ...environment,
        AZURE_SIGNING_ENDPOINT: "http://example.test",
      })
    ).toThrow("HTTPS service endpoint");
    expect(() =>
      buildReleaseConfig({
        arch: "x64",
        platform: "linux",
        channel: "stable",
        notarize: false,
        version: "1.2.0",
        windowsAzureSigning: signing,
      })
    ).toThrow("only to Windows");
  });

  it("Should produce Linux targets and reject invalid release matrices", () => {
    expect(packageMetadata).toMatchObject({
      desktopName: "com.compozy.os.desktop",
      homepage: "https://compozy.com",
    });
    expect(
      buildReleaseConfig({
        arch: "x64",
        channel: "beta",
        notarize: false,
        platform: "linux",
        version: "1.2.0-beta.1+build.7",
      })
    ).toMatchObject({
      linux: {
        artifactName: "CompozyOS-${version}-linux-x64.${ext}",
        detectUpdateChannel: false,
        executableName: "compozyos",
        maintainer: "Compozy",
        syncDesktopName: true,
        target: ["AppImage", "deb", "pacman"],
      },
    });
    for (const input of [
      { arch: "x64", platform: "mac", notarize: false, version: "v1.2.0" },
      { arch: "x64", platform: "windows", notarize: false, version: "1.2.0" },
      { arch: "arm64", platform: "win", notarize: false, version: "1.2.0" },
      { arch: "x64", platform: "win", notarize: true, version: "1.2.0" },
      { arch: "ia32", platform: "mac", notarize: false, version: "1.2.0" },
      { arch: "arm64", platform: "linux", notarize: false, version: "1.2.0" },
      { arch: "x64", platform: "linux", notarize: true, version: "1.2.0" },
      { arch: "x64", platform: "mac", notarize: false, version: "1.2.0", channel: "nightly" },
    ]) {
      expect(() => validateReleaseConfig({ channel: "beta", ...input } as never)).toThrowError();
    }
  });

  it("Should merge mac manifests without losing architecture routing", () => {
    const manifest = (arch: string) => `version: 1.2.0-beta.1
files:
  - url: CompozyOS-1.2.0-beta.1-mac-${arch}.zip
    sha512: ${arch}
    size: 10
  - url: CompozyOS-1.2.0-beta.1-mac-${arch}.dmg
    sha512: ${arch}-dmg
    size: 20
releaseDate: 2026-08-16T12:00:00Z
    `;
    const merged = mergeMacUpdateManifests(manifest("arm64"), manifest("x64"));
    expect(parseUpdateManifest(merged)).toEqual({
      version: "1.2.0-beta.1",
      releaseDate: "2026-08-16T12:00:00Z",
      files: [
        {
          url: "CompozyOS-1.2.0-beta.1-mac-arm64.zip",
          sha512: "arm64",
          size: 10,
        },
        { url: "CompozyOS-1.2.0-beta.1-mac-x64.zip", sha512: "x64", size: 10 },
      ],
    });
    const published = rewriteUpdateManifestURLs(
      merged,
      "https://github.com/compozy/compozy/releases/download/v1.2.0-beta.1"
    );
    expect(parseUpdateManifest(published).files).toEqual([
      {
        url: "https://github.com/compozy/compozy/releases/download/v1.2.0-beta.1/CompozyOS-1.2.0-beta.1-mac-arm64.zip",
        sha512: "arm64",
        size: 10,
      },
      {
        url: "https://github.com/compozy/compozy/releases/download/v1.2.0-beta.1/CompozyOS-1.2.0-beta.1-mac-x64.zip",
        sha512: "x64",
        size: 10,
      },
    ]);
  });

  it("Should keep only the AppImage in the Linux update manifest", () => {
    const manifest = `version: 1.2.0-beta.1
files:
  - url: CompozyOS-1.2.0-beta.1-linux-x64.AppImage
    sha512: appimage
    size: 10
  - url: CompozyOS-1.2.0-beta.1-linux-x64.deb
    sha512: deb
    size: 20
releaseDate: 2026-08-16T12:00:00Z
`;
    expect(
      parseUpdateManifest(selectUpdateManifestFiles(manifest, ["-linux-x64.AppImage"])).files
    ).toEqual([
      {
        url: "CompozyOS-1.2.0-beta.1-linux-x64.AppImage",
        sha512: "appimage",
        size: 10,
      },
    ]);
    expect(() => selectUpdateManifestFiles(manifest, [])).toThrow("suffixes are required");
    expect(() => selectUpdateManifestFiles(manifest, ["-linux-arm64.AppImage"])).toThrow(
      "exactly one file"
    );
  });

  it("Should refresh a finalized mac package without changing the other manifest entry", async () => {
    const root = await mkdtemp(join(tmpdir(), "compozy-finalized-dmg-"));
    try {
      const artifactName = "CompozyOS-1.2.0-beta.1-mac-arm64.dmg";
      const artifactPath = join(root, artifactName);
      await writeFile(artifactPath, "final-dmg", "utf8");
      const manifest = `version: 1.2.0-beta.1
files:
  - url: CompozyOS-1.2.0-beta.1-mac-arm64.zip
    sha512: primary-zip
    size: 10
  - url: ${artifactName}
    sha512: pre-staple-dmg
    size: 7
path: CompozyOS-1.2.0-beta.1-mac-arm64.zip
sha512: primary-zip
releaseDate: 2026-08-16T12:00:00Z
`;

      const refreshed = parseYAML(
        await refreshUpdateManifestFileIntegrity(manifest, artifactPath)
      ) as Record<string, unknown>;
      expect(refreshed).toMatchObject({
        path: "CompozyOS-1.2.0-beta.1-mac-arm64.zip",
        sha512: "primary-zip",
      });
      expect(Reflect.get(refreshed, "files")).toEqual([
        {
          url: "CompozyOS-1.2.0-beta.1-mac-arm64.zip",
          sha512: "primary-zip",
          size: 10,
        },
        {
          url: artifactName,
          sha512:
            "OFHDU28VPvEIZ1iB7yDUeFR4NN34T8J69rJI5mzmM2ojTAi1UNVNP9WxTi0NVrCHH0oAXAghgKF2G5exs+GidA==",
          size: 9,
        },
      ]);
    } finally {
      await rm(root, { recursive: true });
    }
  });

  it("Should reject invalid or conflicting update manifests", () => {
    expect(() => rewriteUpdateManifestURLs("null", "https://example.com")).toThrow(
      "must be an object"
    );
    expect(() => rewriteUpdateManifestURLs("version: 1.0.0", "https://example.com")).toThrow(
      "missing version"
    );
    expect(() =>
      rewriteUpdateManifestURLs(
        "version: 1.0.0\nreleaseDate: now\nfiles:\n  - invalid\n",
        "https://example.com"
      )
    ).toThrow("file is invalid");
    expect(() =>
      rewriteUpdateManifestURLs(
        "version: 1.0.0\nreleaseDate: now\nfiles:\n  - url: app.zip\n",
        "https://example.com"
      )
    ).toThrow("file is incomplete");
    expect(() =>
      rewriteUpdateManifestURLs("version: 1.0.0\nreleaseDate: now\nfiles: []\n", "relative")
    ).toThrow("absolute URL");

    const manifest = (
      version: string,
      arch: string,
      sha512: string,
      date: string
    ) => `version: "${version}"
files:
  - url: CompozyOS-${version}-mac-${arch}.zip
    sha512: ${sha512}
    size: 10
releaseDate: "${date}"
`;
    expect(() =>
      mergeMacUpdateManifests(manifest("1", "arm64", "a", "2"), manifest("2", "x64", "a", "1"))
    ).toThrow("same version");
    expect(() =>
      mergeMacUpdateManifests(manifest("1", "arm64", "a", "2"), manifest("1", "arm64", "b", "1"))
    ).toThrow("Conflicting macOS update manifest entry");
    expect(() =>
      mergeMacUpdateManifests(manifest("1", "arm64", "a", "2"), manifest("1", "arm64", "a", "1"))
    ).toThrow("must contain one arm64 ZIP and one x64 ZIP");
    expect(
      mergeMacUpdateManifests(manifest("1", "arm64", "a", "1"), manifest("1", "x64", "a", "2"))
    ).toContain('releaseDate: "2"');
  });

  it("Should refuse a mac update zip whose framework symlink was dereferenced", () => {
    const requiredSymlinks = requiredMacZipSymlinks("CompozyOS.app");
    const entries = new Map(requiredSymlinks.map(path => [path, "lrwxr-xr-x"]));
    const corruptedSymlink = requiredSymlinks[0];
    if (!corruptedSymlink) throw new Error("The macOS symlink policy is empty.");
    entries.set(corruptedSymlink, "-rwxr-xr-x");
    expect(() => assertMacZipSymlinks("CompozyOS.app", entries)).toThrow(/lost required symlink/u);
    expect(() => requiredMacZipSymlinks("CompozyOS")).toThrow("must contain one app bundle");
  });

  it("Should reject unknown duplicate and invalid boolean release flags", () => {
    expect(() => parseReleaseScriptFlags(["--unknown", "value"], ["version"], ["version"])).toThrow(
      "Unknown"
    );
    expect(() =>
      parseReleaseScriptFlags(
        ["--version", "1.0.0", "--version", "1.0.1"],
        ["version"],
        ["version"]
      )
    ).toThrow("Duplicate");
    expect(() => parseBooleanFlag("yes", "notarize")).toThrow("true or false");
  });

  it("Should fail closed while preparing Apple ID notarization", () => {
    const environment = {
      APPLE_APP_SPECIFIC_PASSWORD: "app-password",
      APPLE_ID: "release@example.com",
      APPLE_TEAM_ID: "ABCDE12345",
    };
    expect(appleIDNotaryArguments(environment)).toEqual([
      "--apple-id",
      "release@example.com",
      "--password",
      "app-password",
      "--team-id",
      "ABCDE12345",
    ]);
    for (const missing of Object.keys(environment)) {
      expect(() => appleIDNotaryArguments({ ...environment, [missing]: "" })).toThrow(missing);
    }
  });

  it("Should parse zipinfo metadata separately from paths", () => {
    const listing = [
      "drwxr-xr-x  3.0 unx        0 bx        0 stor 26-Aug-16 12:24 CompozyOS.app/",
      "lrwxr-xr-x  3.0 unx       21 bx       21 stor 26-Aug-16 12:25 CompozyOS.app/Contents/Frameworks/Electron Framework.framework/Electron Framework",
    ].join("\n");
    expect(parseZipInfoLongListing(listing)).toEqual(
      new Map([
        ["CompozyOS.app/", "drwxr-xr-x"],
        [
          "CompozyOS.app/Contents/Frameworks/Electron Framework.framework/Electron Framework",
          "lrwxr-xr-x",
        ],
      ])
    );
  });
});
