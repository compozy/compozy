import { chmod, copyFile, mkdir, readFile, writeFile } from "node:fs/promises";
import { join, resolve } from "node:path";

import { executableSha256File } from "../src/bootstrap/executable-digest";
import { RUNTIME_BUNDLE_MANIFEST_SCHEMA_VERSION } from "../src/bootstrap/bundle-integrity";

const desktopRoot = join(import.meta.dir, "..");
const repositoryRoot = resolve(desktopRoot, "..");
const output = join(desktopRoot, ".artifacts", "runtime");
const runtimeName = process.platform === "win32" ? "compozy.exe" : "compozy";
const runtimePath = join(output, runtimeName);
const strictSemver = /^\d+\.\d+\.\d+(?:-[0-9A-Za-z.-]+)?(?:\+[0-9A-Za-z.-]+)?$/u;
await mkdir(output, { recursive: true });

const packageMetadata: unknown = JSON.parse(
  await readFile(join(desktopRoot, "package.json"), "utf8")
);
if (
  !packageMetadata ||
  typeof packageMetadata !== "object" ||
  typeof Reflect.get(packageMetadata, "version") !== "string" ||
  !strictSemver.test(Reflect.get(packageMetadata, "version"))
) {
  throw new Error("The desktop package version must be a semantic version.");
}
const version =
  process.env.COMPOZY_RELEASE_VERSION?.trim() || Reflect.get(packageMetadata, "version");
if (!strictSemver.test(version)) {
  throw new Error("COMPOZY_RELEASE_VERSION must be strict unprefixed SemVer.");
}
const minAppVersion = process.env.COMPOZY_MIN_APP_VERSION?.trim() || version;
if (!strictSemver.test(minAppVersion)) {
  throw new Error("COMPOZY_MIN_APP_VERSION must be strict unprefixed SemVer.");
}

function gitMetadata(format: string): string {
  const result = Bun.spawnSync(["git", "show", "-s", `--format=${format}`, "HEAD"], {
    cwd: repositoryRoot,
    stdout: "pipe",
    stderr: "pipe",
  });
  if (result.exitCode !== 0) {
    throw new Error(result.stderr.toString().trim() || "Could not read the build commit metadata.");
  }
  const value = result.stdout.toString().trim();
  if (!value) throw new Error("The build commit metadata is empty.");
  return value;
}

const commit = process.env.COMPOZY_BUILD_COMMIT?.trim() || gitMetadata("%h");
const buildDate = process.env.COMPOZY_BUILD_DATE?.trim() || gitMetadata("%cI");
const ldflags = [
  // Omit the symbol table and DWARF, as the CLI release does. Panic traces and pprof do not need them.
  "-s -w",
  `-X github.com/compozy/compozy/internal/version.Version=${version}`,
  `-X github.com/compozy/compozy/internal/version.Commit=${commit}`,
  `-X github.com/compozy/compozy/internal/version.BuildDate=${buildDate}`,
  `-X github.com/compozy/compozy/internal/version.MinAppVersion=${minAppVersion}`,
  ...(process.env.COMPOZY_RELEASE_BUILD === "1"
    ? [
        "-X github.com/compozy/compozy/internal/version.SignInRequired=true",
        `-X github.com/compozy/compozy/internal/update.appleTeamBridge=${version}`,
      ]
    : []),
].join(" ");

if (process.env.COMPOZY_RELEASE_BUILD === "1" || process.env.COMPOZY_RELEASE_CHANNEL) {
  const notices = Bun.spawn(
    ["go", "run", "github.com/magefile/mage@v1.17.2", "thirdPartyNotices"],
    {
      cwd: repositoryRoot,
      stdout: "inherit",
      stderr: "inherit",
    }
  );
  if ((await notices.exited) !== 0) throw new Error("Could not prepare the third-party notices.");
  await copyFile(
    join(repositoryRoot, ".artifacts", "THIRD_PARTY_NOTICES.md"),
    join(output, "THIRD_PARTY_NOTICES.md")
  );
  await copyFile(join(repositoryRoot, "LICENSE"), join(output, "LICENSE"));
}

const build = Bun.spawn(
  ["go", "build", "-trimpath", "-ldflags", ldflags, "-o", runtimePath, "./cmd/compozy"],
  {
    cwd: repositoryRoot,
    stdout: "inherit",
    stderr: "inherit",
  }
);
const exitCode = await build.exited;
if (exitCode !== 0) throw new Error(`Bundled runtime build exited with status ${exitCode}.`);
if (process.platform !== "win32") await chmod(runtimePath, 0o700);
const manifest = {
  schema_version: RUNTIME_BUNDLE_MANIFEST_SCHEMA_VERSION,
  asset: runtimeName,
  sha256: (await executableSha256File(runtimePath)).toString("hex"),
};
await writeFile(join(output, "runtime-manifest.json"), `${JSON.stringify(manifest, null, 2)}\n`, {
  encoding: "utf8",
  mode: 0o600,
});
