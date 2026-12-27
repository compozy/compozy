import { mkdir, writeFile } from "node:fs/promises";
import { dirname, resolve } from "node:path";

import {
  buildReleaseConfig,
  windowsAzureSigningFromEnvironment,
} from "../src/release/release-config";
import {
  parseBooleanFlag,
  parseReleaseArch,
  parseReleaseChannel,
  parseReleasePlatform,
  parseReleaseScriptFlags,
  requiredReleaseFlag,
} from "../src/release/release-script-flags";
import { prepareMacKeychain } from "./prepare-mac-keychain";

const values = parseReleaseScriptFlags(
  process.argv.slice(2),
  ["arch", "channel", "notarize", "output", "platform", "version"],
  ["arch", "channel", "notarize", "platform", "version"]
);
const output = resolve(values.get("output") ?? ".artifacts/release-config.json");
const platform = parseReleasePlatform(values.get("platform"));
const windowsAzureSigning =
  platform === "win" ? windowsAzureSigningFromEnvironment(process.env) : undefined;
const notarize = parseBooleanFlag(values.get("notarize"), "notarize");
const macKeychain =
  platform === "mac" && notarize ? await prepareMacKeychain(process.env) : undefined;
const config = buildReleaseConfig({
  arch: parseReleaseArch(values.get("arch")),
  channel: parseReleaseChannel(values.get("channel")),
  notarize,
  platform,
  ...(windowsAzureSigning ? { windowsAzureSigning } : {}),
  ...(macKeychain ? { macKeychain } : {}),
  version: requiredReleaseFlag(values, "version"),
});
await mkdir(dirname(output), { recursive: true });
await writeFile(output, `${JSON.stringify(config, null, 2)}\n`, { mode: 0o600 });
