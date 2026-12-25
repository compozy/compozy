import { constants, type Dirent } from "node:fs";
import { type FileHandle, open, readdir, realpath, stat } from "node:fs/promises";
import { homedir } from "node:os";
import { join, sep } from "node:path";

const localState = "Local State";
const store = "Cookies";
const storeFiles = [store, `${store}-journal`, `${store}-wal`];
// Base64 adds one third, and the answer must fit in one relay message.
const maxBytes = 32 * 1024 * 1024;

type Failure = "denied" | "missing" | "empty" | "unknown_format" | "changed" | "failed";

/** The daemon selects one of these folders by name and never gives a path. */
const roots = {
  chrome: ["Google", "Chrome"],
  dia: ["Dia", "User Data"],
} as const;

export interface ChromeFilesRequest {
  /** The browser. A daemon from before the second source sends none, and means Chrome. */
  source?: string;
  operation?: string;
  profile?: string;
}

export interface ChromeFilesAnswer {
  failure?: Failure;
  version?: string;
  folders?: string[];
  /** Base64. The cookies in the files stay encrypted, and only the daemon has the key. */
  files?: Record<string, string>;
}

class ReadFailure extends Error {
  constructor(readonly failure: Failure) {
    super(failure);
  }
}

function errorCode(error: unknown): unknown {
  return error instanceof Error && "code" in error ? error.code : undefined;
}

function failureOf(error: unknown): Failure {
  if (error instanceof ReadFailure) return error.failure;
  const code = errorCode(error);
  if (code === "EPERM" || code === "EACCES") return "denied";
  return code === "ENOENT" || code === "ENOTDIR" ? "missing" : "failed";
}

/** Gives undefined for a file that does not exist. */
async function optional<Value>(read: Promise<Value>): Promise<Value | undefined> {
  try {
    return await read;
  } catch (error) {
    if (errorCode(error) === "ENOENT") return undefined;
    throw error;
  }
}

/** Follows the links of a path. The app has its own rights, so a link must not lead out of the browser folder. */
async function inside(root: string, path: string): Promise<string> {
  const target = await realpath(path);
  if (!target.startsWith(root + sep)) throw new ReadFailure("missing");
  return target;
}

/** The path has no links. The open fails if a link replaces the file after the check. */
async function readBounded(path: string, limit: number): Promise<Buffer> {
  let file: FileHandle | undefined;
  try {
    file = await open(path, constants.O_RDONLY | constants.O_NOFOLLOW);
    const { size } = await file.stat();
    if (size > limit) throw new ReadFailure("failed");
    // Chrome can write now, so the limit counts the bytes of this read and not a later size.
    const data = Buffer.alloc(size);
    let length = 0;
    while (length < size) {
      const { bytesRead } = await file.read(data, length, size - length, length);
      if (!bytesRead) break;
      length += bytesRead;
    }
    return data.subarray(0, length);
  } finally {
    await file?.close();
  }
}

function plainFolderName(name: string | undefined): name is string {
  return Boolean(name) && name !== "." && name !== ".." && !/[/\\\p{Cc}]/u.test(name ?? "");
}

/** Chrome moves the store to `Network` and leaves a marker file there. */
async function storeFolder(root: string, profile: string | undefined): Promise<string> {
  if (!plainFolderName(profile)) throw new ReadFailure("missing");
  const folder = await inside(root, join(root, profile));
  if (!(await stat(folder)).isDirectory()) throw new ReadFailure("missing");
  const moved = join(folder, "Network");
  const marker = await optional(stat(join(moved, "NetworkDataMigrated")));
  return marker ? inside(root, moved) : folder;
}

/** Has the same form as the version that the daemon makes when it reads the folder itself. */
async function storeVersion(root: string, folder: string): Promise<string> {
  let version = "";
  for (const name of storeFiles) {
    const file = await optional(
      inside(root, join(folder, name)).then(path => stat(path, { bigint: true }))
    );
    if (!file && name === store) throw new ReadFailure("empty");
    if (file && !file.isFile()) throw new ReadFailure("unknown_format");
    version += file ? `${file.size}:${file.mtimeNs};` : "-;";
  }
  return version;
}

/** A link counts if it leads to a folder inside the browser folder. */
async function isFolder(root: string, entry: Dirent): Promise<boolean> {
  if (!entry.isSymbolicLink()) return entry.isDirectory();
  try {
    return (await stat(await inside(root, join(root, entry.name)))).isDirectory();
  } catch {
    return false;
  }
}

async function profiles(root: string): Promise<ChromeFilesAnswer> {
  const data = await readBounded(await inside(root, join(root, localState)), maxBytes);
  const folders: string[] = [];
  for (const entry of await readdir(root, { withFileTypes: true }))
    if (await isFolder(root, entry)) folders.push(entry.name);
  return {
    folders,
    files: { [localState]: data.toString("base64") },
  };
}

async function copyStore(root: string, folder: string): Promise<ChromeFilesAnswer> {
  const version = await storeVersion(root, folder);
  const files: Record<string, string> = {};
  let left = maxBytes;
  for (const name of storeFiles) {
    const limit = left;
    const data = await optional(
      inside(root, join(folder, name)).then(path => readBounded(path, limit))
    );
    if (!data) continue;
    left -= data.length;
    files[name] = data.toString("base64");
  }
  if ((await storeVersion(root, folder)) !== version) throw new ReadFailure("changed");
  return { version, files };
}

/**
 * Reads the Chrome or Dia folder of the user for the daemon. Since macOS 27, the user can allow this folder
 * to an app alone, but not to the daemon.
 */
export async function readChromeFiles({
  source = "chrome",
  operation,
  profile,
}: ChromeFilesRequest = {}): Promise<ChromeFilesAnswer> {
  try {
    if (source !== "chrome" && source !== "dia") return { failure: "failed" };
    const root = await realpath(
      join(homedir(), "Library", "Application Support", ...roots[source])
    );
    switch (operation) {
      case "profiles":
        return await profiles(root);
      case "version":
        return { version: await storeVersion(root, await storeFolder(root, profile)) };
      case "copy":
        return await copyStore(root, await storeFolder(root, profile));
      default:
        return { failure: "failed" };
    }
  } catch (error) {
    return { failure: failureOf(error) };
  }
}
