import { readFile, readdir, stat } from "node:fs/promises";
import { join } from "node:path";

import { driverArchive } from "./archives";

// Release signing changes the Windows PE bytes after staging. The release job
// checks every final signature. The receipt identifies the checked archive.
export async function verifyExecutablePackage(directory: string) {
  const pin = driverArchive();
  const expected = [
    "LICENSE",
    "THIRD_PARTY_NOTICES.md",
    "driver.json",
    "input-detector.exe",
    "cua-driver.exe",
    "cua-driver-uia.exe",
  ];
  const files = await readdir(directory, { withFileTypes: true });
  if (
    files.length !== expected.length ||
    files.some(file => !file.isFile() || !expected.includes(file.name))
  )
    throw new Error("invalid_driver_inventory");
  for (const file of expected) {
    if (!(await stat(join(directory, file))).size) throw new Error("invalid_driver_inventory");
  }
  const receipt = JSON.parse(await readFile(join(directory, "driver.json"), "utf8"));
  if (receipt.archive !== pin.url || receipt.archive_sha256 !== pin.sha256)
    throw new Error("invalid_driver_receipt");
}
