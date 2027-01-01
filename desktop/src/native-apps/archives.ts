import { createHash } from "node:crypto";

// https://github.com/trycua/cua/releases/tag/cua-driver-rs-v0.91.0
// Commit cb5bef92c6c4c0acaa693a6ba6b2247d16a0f5c0. The CLI archives contain the MIT license and notices.
const version = "0.91.0";
const pins = {
  "darwin-arm64": [11692697, "d4883304525f52c88004ff75c900b687dd32fea55a570285c52da6aba5d9c53e"],
  "darwin-x86_64": [12794515, "887fa9c1f1866f2818e52838d18e544b82eaad59723c12532689e3dc5ceba17f"],
  "linux-x86_64": [14836183, "d8f641a64a6dd994ff082c91c992f7a00a8517d1ef0d34e5d2ffe0378c71c81e"],
  "windows-x86_64": [18729984, "3368d5f854095cd20d80d01f2a84acd0ef89e9dacf85c63d15f0563ca287b234"],
} as const;

export function driverArchive(platform = process.platform, arch = process.arch) {
  const target = `${platform === "win32" ? "windows" : platform}-${arch === "x64" ? "x86_64" : arch}`;
  if (!Object.hasOwn(pins, target)) throw new Error("unsupported_driver_archive");
  const [size, sha256] = pins[target as keyof typeof pins];
  const folder = `cua-driver-rs-${version}-${target}-cli`;
  const name = folder + (platform === "win32" ? ".zip" : ".tar.gz");
  const url = `https://github.com/trycua/cua/releases/download/cua-driver-rs-v${version}/${name}`;
  return { version, name, folder, size, sha256, url };
}

export function verifyDriverArchive(bytes: Uint8Array, pin: { size: number; sha256: string }) {
  if (
    bytes.byteLength !== pin.size ||
    createHash("sha256").update(bytes).digest("hex") !== pin.sha256
  ) {
    throw new Error("invalid_driver_archive");
  }
}
