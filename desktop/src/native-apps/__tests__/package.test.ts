import { createHash } from "node:crypto";
import { join } from "node:path";

import { describe, expect, it } from "vitest";

import { buildReleaseConfig } from "../../release/release-config";
import { driverArchive, verifyDriverArchive } from "../archives";
import { driverPath, packagedDriver, validateDriverSocket } from "../driver";

// SC-010. The release package owns the archive boundary. The signed job checks real bytes and signatures.
describe("desktop driver package", () => {
  it("Should reject changed bytes and truncated archives before extraction", () => {
    const bytes = Buffer.from("archive");
    const pin = { size: bytes.length, sha256: createHash("sha256").update(bytes).digest("hex") };
    verifyDriverArchive(bytes, pin);
    expect(() => verifyDriverArchive(Buffer.from("Archive"), pin)).toThrow(
      "invalid_driver_archive"
    );
    expect(() => verifyDriverArchive(bytes.subarray(1), pin)).toThrow("invalid_driver_archive");
    expect(() => driverArchive("linux", "arm64")).toThrow("unsupported_driver_archive");
  });

  it("Should include only the release resources and preserve only the nested Mac signature", () => {
    for (const [platform, os, arch] of [
      ["mac", "darwin", "arm64"],
      ["mac", "darwin", "x64"],
      ["linux", "linux", "x64"],
      ["win", "win32", "x64"],
    ] as const) {
      const config = buildReleaseConfig({
        platform,
        arch,
        channel: "beta",
        version: "1.0.0",
        notarize: platform === "mac",
      });
      const options = config[platform] as {
        extraResources: { from: string; to: string }[];
        signIgnore?: string;
      };
      expect(options.extraResources).toEqual([
        { from: ".artifacts/native-apps", to: "native-apps" },
      ]);
      const pin = driverArchive(os, arch);
      expect(pin.url).toBe(
        `https://github.com/trycua/cua/releases/download/cua-driver-rs-v${pin.version}/${pin.name}`
      );
      expect(pin.sha256).toMatch(/^[a-f0-9]{64}$/u);
      if (platform !== "mac") continue;
      const skip = new RegExp(options.signIgnore ?? "", "u");
      const root = "/CompozyOS.app/Contents/Resources/native-apps";
      expect(skip.test(root + "/CuaDriver.app")).toBe(true);
      expect(skip.test(root + "/CuaDriver.app/Contents/MacOS/cua-driver")).toBe(true);
      expect(skip.test(root + "/input-detector")).toBe(false);
      expect(skip.test(root + "/CuaDriver.app-copy")).toBe(false);
    }
  });

  it("Should reject socket names that exceed the Unix byte limit", () => {
    for (const [platform, limit] of [
      ["darwin", 103],
      ["linux", 107],
    ] as const) {
      const path = "/" + "é".repeat((limit - 1) / 2);
      validateDriverSocket(path, platform);
      expect(() => validateDriverSocket(path + "x", platform)).toThrow("driver_socket_too_long");
    }
    validateDriverSocket("a".repeat(108), "win32");
    expect(() => validateDriverSocket("/tmp/x\0y")).toThrow("missing_driver_boundary");
  });

  it("Should restrict the driver to the embedded service with telemetry disabled", () => {
    expect(driverPath("native-apps", "darwin")).toBe(
      join("native-apps", "CuaDriver.app", "Contents", "MacOS", "cua-driver")
    );
    expect(driverPath("native-apps", "win32")).toBe(join("native-apps", "cua-driver.exe"));
    expect(driverPath("native-apps", "linux")).toBe(join("native-apps", "cua-driver"));
    expect(() => packagedDriver("native-apps", "private", "")).toThrow("missing_driver_boundary");
    const launch = packagedDriver("native-apps", "private", "grants");
    expect(launch.args).toEqual([
      "serve",
      "--embedded",
      "--parent-liveness-stdio",
      "--no-automation-prompts",
      "--socket",
      "private",
      "--host-bundle-id",
      "com.compozy.os",
      "--permission-mode",
      "bounded",
      "--capability-manifest",
      "grants",
    ]);
    expect(launch.env.CUA_DRIVER_RS_TELEMETRY_ENABLED).toBe("false");
    expect(launch.env.CUA_DRIVER_RS_UPDATE_CHECK).toBe("false");
    expect(launch.env.CUA_TELEMETRY).toBe("0");
    expect(launch.env).not.toHaveProperty("CUA_DRIVER_DANGEROUSLY_BYPASS_APPROVALS");
  });
});
