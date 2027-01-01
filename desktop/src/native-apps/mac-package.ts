import { execFile } from "node:child_process";
import { createHash } from "node:crypto";
import { readFile, readdir, stat } from "node:fs/promises";
import { join } from "node:path";
import { promisify } from "node:util";

import { driverArchive } from "./archives";
import { driverPath } from "./driver";

const files = [
  "CuaDriver.app",
  "LICENSE",
  "THIRD_PARTY_NOTICES.md",
  "driver.json",
  "input-detector",
];

// Staging verifies the archive. Check its receipt and the nested signature again before launch.
export async function verifyMacPackage(
  directory: string,
  arch = process.arch,
  verify: (
    file: string,
    args: string[],
    options: { timeout: number }
  ) => Promise<unknown> = promisify(execFile)
) {
  const pin = driverArchive("darwin", arch);
  const names = await readdir(directory);
  if (names.length !== files.length || names.some(name => !files.includes(name))) {
    throw new Error("invalid_driver_inventory");
  }
  for (const file of ["LICENSE", "THIRD_PARTY_NOTICES.md"]) {
    const info = await stat(join(directory, file));
    if (!info.isFile() || !info.size) throw new Error("missing_driver_notices");
  }
  const receipt = JSON.parse(await readFile(join(directory, "driver.json"), "utf8"));
  const hash = createHash("sha256")
    .update(await readFile(driverPath(directory, "darwin")))
    .digest("hex");
  if (
    receipt.archive !== pin.url ||
    receipt.archive_sha256 !== pin.sha256 ||
    receipt.extracted_sha256 !== hash
  ) {
    throw new Error("invalid_driver_receipt");
  }
  await verify(
    "/usr/bin/codesign",
    ["--verify", "--deep", "--strict", join(directory, "CuaDriver.app")],
    { timeout: 5000 }
  );
}
