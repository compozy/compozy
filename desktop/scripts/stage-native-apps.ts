import { execFileSync } from "node:child_process";
import { createHash } from "node:crypto";
import { chmod, cp, mkdir, mkdtemp, readFile, rm, writeFile } from "node:fs/promises";
import { join } from "node:path";

import { driverArchive, verifyDriverArchive } from "../src/native-apps/archives";
import { compileDetector } from "../src/native-apps/build-detector";
import { driverPath } from "../src/native-apps/driver";

const artifacts = join(import.meta.dir, "../.artifacts");
const output = join(artifacts, "native-apps");
const pin = driverArchive();
await mkdir(artifacts, { recursive: true });
const temp = await mkdtemp(join(artifacts, "driver-"));
try {
  const file = join(temp, pin.name);
  execFileSync(
    "curl",
    [
      "--proto",
      "=https",
      "--proto-redir",
      "=https",
      "--fail",
      "--location",
      "--max-time",
      "120",
      "--max-filesize",
      String(pin.size),
      "--output",
      file,
      pin.url,
    ],
    { timeout: 130_000 }
  );
  verifyDriverArchive(await readFile(file), pin);
  const tar =
    process.platform === "win32"
      ? join(process.env.SystemRoot ?? "C:\\Windows", "System32", "tar.exe")
      : "tar";
  execFileSync(tar, ["-xf", pin.name], { cwd: temp, timeout: 60_000 });
  const root = process.platform === "linux" ? temp : join(temp, pin.folder);
  const files =
    process.platform === "darwin"
      ? ["CuaDriver.app"]
      : process.platform === "win32"
        ? ["cua-driver.exe", "cua-driver-uia.exe"]
        : ["cua-driver"];
  await rm(output, { recursive: true, force: true });
  await mkdir(output);
  for (const name of [...files, "LICENSE", "THIRD_PARTY_NOTICES.md"]) {
    await cp(join(root, name), join(output, name), { recursive: true });
  }
  if (process.platform === "linux") {
    // The detector links the XRes client library statically.
    await cp("/usr/share/doc/libxres-dev/copyright", join(output, "LICENSE-XRes"), {
      dereference: true,
    });
  }
  const executable = driverPath(output);
  if (process.platform !== "win32") await chmod(executable, 0o755);
  if (process.platform === "darwin") {
    execFileSync("codesign", ["--verify", "--strict", "--deep", join(output, "CuaDriver.app")]);
  }
  const sha256 = createHash("sha256")
    .update(await readFile(executable))
    .digest("hex");
  const receipt = { archive: pin.url, archive_sha256: pin.sha256, extracted_sha256: sha256 };
  await writeFile(join(output, "driver.json"), JSON.stringify(receipt, null, 2) + "\n");
  compileDetector(output);
  console.log(JSON.stringify(receipt));
} finally {
  await rm(temp, { recursive: true, force: true });
}
