import { mkdtemp, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";

import { setLocalePreference } from "@compozy/i18n";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { buildReleaseConfig } from "../../release/release-config";
import { deviceKeySetup } from "../device-keys";

const GROUP = "TEAM123456.com.compozy.os.webauthn";

let appPath: string;
beforeEach(async () => {
  setLocalePreference("en");
  appPath = await mkdtemp(join(tmpdir(), "compozy-device-keys-"));
});
afterEach(async () => {
  await rm(appPath, { recursive: true });
});

const fakeApp = () => ({ configureWebAuthn: vi.fn(), getAppPath: () => appPath });

/** The package.json of a packaged app has the metadata of its release configuration. */
async function writeReleaseMetadata(signed: boolean): Promise<void> {
  const { extraMetadata } = buildReleaseConfig({
    arch: "arm64",
    channel: "stable",
    notarize: true,
    platform: "mac",
    version: "1.2.0",
    ...(signed
      ? {
          macKeychain: {
            accessGroup: GROUP,
            entitlements: "/signing/entitlements.mac.plist",
            provisioningProfile: "/signing/embedded.provisionprofile",
          },
        }
      : {}),
  });
  await writeFile(join(appPath, "package.json"), JSON.stringify(extraMetadata));
}

// Suite: WebAuthn in the desktop app (UT-016)
// Invariant: the app keeps keys only in a build that is signed with the keychain group, and never
// turns on synced passkeys.
// Owner: Electron application boundary. Canonical suite: device-keys.test.ts.
describe("desktop device keys", () => {
  it("Should use the keychain group of a signed release without synced passkeys", async () => {
    await writeReleaseMetadata(true);
    const app = fakeApp();
    const onError = vi.fn();
    const configure = await deviceKeySetup(app, { error: onError });

    configure();

    expect(app.configureWebAuthn).toHaveBeenCalledExactlyOnceWith({
      touchID: { keychainAccessGroup: GROUP, promptReason: "verify your identity on $1" },
      platformPasskeys: false,
    });
    expect(onError).not.toHaveBeenCalled();
  });

  it("Should change the reason of the system check with the language", async () => {
    await writeReleaseMetadata(true);
    const app = fakeApp();
    const configure = await deviceKeySetup(app, { error: vi.fn() });
    configure();
    setLocalePreference("pt-BR");

    configure();

    expect(app.configureWebAuthn).toHaveBeenLastCalledWith({
      touchID: { keychainAccessGroup: GROUP, promptReason: "verificar sua identidade em $1" },
      platformPasskeys: false,
    });
  });

  it("Should configure nothing in a build without the entitlement", async () => {
    await writeReleaseMetadata(false);
    const app = fakeApp();
    const onError = vi.fn();

    (await deviceKeySetup(app, { error: onError }))();

    expect(app.configureWebAuthn).not.toHaveBeenCalled();
    expect(onError).not.toHaveBeenCalled();
  });

  it("Should start without device keys when the metadata cannot be read", async () => {
    const app = fakeApp();
    const onError = vi.fn();

    (await deviceKeySetup(app, { error: onError }))();

    expect(app.configureWebAuthn).not.toHaveBeenCalled();
    expect(onError).toHaveBeenCalledTimes(1);
  });
});
