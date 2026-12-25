// Keep these changes scoped to the pinned GoReleaser launcher. Remove them when
// the upstream launcher stages files, cleans temporary data and preserves exits.
import { readFileSync, writeFileSync } from "node:fs";
import { join } from "node:path";

const root = process.argv[2];
const { archives } = JSON.parse(readFileSync(join(root, "package.json"), "utf8"));
for (const platform of ["darwin-arm64", "darwin-x64", "linux-arm64", "linux-x64", "win32-x64"]) {
  const archive = archives[platform];
  const file = platform.startsWith("win32-") ? "compozy.exe" : "compozy";
  if (
    archive?.format !== "tar.gz" ||
    archive.bins?.length !== 1 ||
    archive.bins[0] !== file ||
    archive.checksum?.algorithm !== "sha256" ||
    !/^[a-f0-9]{64}$/.test(archive.checksum.digest)
  ) {
    throw new Error("Invalid release archive for " + platform);
  }
}

const path = join(root, "lib.js");
let source = readFileSync(path, "utf8");
function replace(anchor, value) {
  const index = source.indexOf(anchor);
  if (index === -1 || index !== source.lastIndexOf(anchor)) {
    throw new Error("GoReleaser launcher changed at " + anchor);
  }
  source = source.slice(0, index) + value + source.slice(index + anchor.length);
}

replace('import fs from "fs";', 'import fs from "fs";\nimport os from "node:os";');
replace(
  "return result.status;",
  `if (result.error) return 1;
  const signal = os.constants.signals[result.signal];
  return result.status ?? (signal ? 128 + signal : 1);`
);
replace(
  'let tmp = fs.mkdtempSync("archive-");',
  `const tmp = fs.mkdtempSync(path.join(os.tmpdir(), "compozy-npm-"));
    let stage;
    try {`
);

// All supported platforms have one tar.gz and one program. Keep GoReleaser's
// download, digest verification and extraction, then publish the file atomically.
const start = source.indexOf("if (!fs.existsSync(binDir)) {");
const end = source.indexOf("console.log(`Installed ");
const extract = source.slice(start, end);
if (
  start < 0 ||
  end < start ||
  !extract.includes("await extractTar(") ||
  !extract.includes('case "tar.gz":')
) {
  throw new Error("GoReleaser extraction changed");
}
replace(
  extract,
  `stage = fs.mkdtempSync(path.join(__dirname, ".compozy-stage-"));
      await extractTar(archivePath, archive.bins, stage, archive.wrappedIn);
      fs.mkdirSync(binDir, { recursive: true });
      const program = archive.bins[0];
      fs.renameSync(path.join(stage, program), path.join(binDir, program));
    } finally {
      try {
        if (stage) fs.rmSync(stage, { recursive: true, force: true });
      } finally {
        fs.rmSync(tmp, { recursive: true, force: true });
      }
    }
    `
);
replace(
  "console.log(`Downloading ${url} to ${filename}...`);",
  "console.error(`Downloading ${filename}...`);"
);
if (source.match(/console\.log\(/g)?.length !== 4) {
  throw new Error("GoReleaser progress output changed");
}
writeFileSync(path, source.replaceAll("console.log(", "console.error("));
