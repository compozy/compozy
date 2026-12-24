import { type FileHandle, open, readdir, stat } from "node:fs/promises";
import { homedir } from "node:os";
import { join } from "node:path";

const localState = "Local State";
const store = "Cookies";
const storeFiles = [store, `${store}-journal`, `${store}-wal`];
// Base64 adds one third, and the answer must fit in one relay message.
const maxBytes = 32 * 1024 * 1024;

type Failure = "denied" | "missing" | "empty" | "unknown_format" | "changed" | "failed";

export interface ChromeFilesRequest {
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

async function readBounded(path: string, limit: number): Promise<Buffer> {
  let file: FileHandle | undefined;
  try {
    file = await open(path, "r");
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
  const folder = join(root, profile);
  if (!(await stat(folder)).isDirectory()) throw new ReadFailure("missing");
  const moved = join(folder, "Network");
  return (await optional(stat(join(moved, "NetworkDataMigrated")))) ? moved : folder;
}

/** Has the same form as the version that the daemon makes when it reads the folder itself. */
async function storeVersion(folder: string): Promise<string> {
  let version = "";
  for (const name of storeFiles) {
    const file = await optional(stat(join(folder, name), { bigint: true }));
    if (!file && name === store) throw new ReadFailure("empty");
    if (file && !file.isFile()) throw new ReadFailure("unknown_format");
    version += file ? `${file.size}:${file.mtimeNs};` : "-;";
  }
  return version;
}

async function profiles(root: string): Promise<ChromeFilesAnswer> {
  const data = await readBounded(join(root, localState), maxBytes);
  const entries = await readdir(root, { withFileTypes: true });
  return {
    folders: entries.filter(entry => entry.isDirectory()).map(entry => entry.name),
    files: { [localState]: data.toString("base64") },
  };
}

async function copyStore(folder: string): Promise<ChromeFilesAnswer> {
  const version = await storeVersion(folder);
  const files: Record<string, string> = {};
  let left = maxBytes;
  for (const name of storeFiles) {
    const data = await optional(readBounded(join(folder, name), left));
    if (!data) continue;
    left -= data.length;
    files[name] = data.toString("base64");
  }
  if ((await storeVersion(folder)) !== version) throw new ReadFailure("changed");
  return { version, files };
}

/**
 * Reads the Chrome folder of the user for the daemon. Since macOS 27, the user can allow this folder to
 * an app alone, but not to the daemon. The daemon never gives a path.
 */
export async function readChromeFiles({
  operation,
  profile,
}: ChromeFilesRequest = {}): Promise<ChromeFilesAnswer> {
  const root = join(homedir(), "Library", "Application Support", "Google", "Chrome");
  try {
    switch (operation) {
      case "profiles":
        return await profiles(root);
      case "version":
        return { version: await storeVersion(await storeFolder(root, profile)) };
      case "copy":
        return await copyStore(await storeFolder(root, profile));
      default:
        return { failure: "failed" };
    }
  } catch (error) {
    return { failure: failureOf(error) };
  }
}
