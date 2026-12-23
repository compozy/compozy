import { open } from "node:fs/promises";
import { dirname, join } from "node:path";

// Layout from Electron's docs/tutorial/fuses.md: sentinel, version byte, length byte, one byte per fuse.
const sentinel = Buffer.from("dL7pKGdnNz796PbbjQWNKmHXBZaB9tsX");
const wireVersion = 1;
/** `FuseV1Options.EnableCookieEncryption` of @electron/fuses. */
const cookieEncryptionIndex = 1;
const fuseEnabled = 0x31;
const chunkSize = 4 * 1024 * 1024;
const recordSize = sentinel.length + 2 + cookieEncryptionIndex + 1;

function enabledAt(bytes: Buffer, position: number): boolean {
  const wire = position + sentinel.length;
  return (
    bytes[wire] === wireVersion &&
    bytes[wire + 1]! > cookieEncryptionIndex &&
    bytes[wire + 2 + cookieEncryptionIndex] === fuseEnabled
  );
}

/** A universal binary has one fuse wire per architecture. All of them must be on. */
export async function readCookieEncryptionFuse(binary: string): Promise<boolean> {
  const file = await open(binary, "r");
  try {
    const buffer = Buffer.allocUnsafe(chunkSize + recordSize);
    let kept = 0;
    let found = false;
    for (;;) {
      const { bytesRead } = await file.read(buffer, kept, chunkSize, null);
      if (bytesRead === 0) break;
      const end = kept + bytesRead;
      const view = buffer.subarray(0, end);
      let next = 0;
      for (;;) {
        const position = view.indexOf(sentinel, next);
        if (position === -1 || position + recordSize > end) break;
        if (!enabledAt(view, position)) return false;
        found = true;
        next = position + recordSize;
      }
      // Keep the tail so a wire that crosses two reads stays whole, and is not read twice.
      const tail = Math.max(next, end - recordSize + 1);
      buffer.copyWithin(0, tail, end);
      kept = end - tail;
    }
    if (!found) throw new Error("The Electron binary has no fuse wire.");
    return true;
  } finally {
    await file.close();
  }
}

let active: Promise<boolean> | undefined;

/**
 * Says if this running app encrypts its cookie store. Electron has no API for the state of a fuse,
 * and a build constant can differ from the packaged binary, so the binary itself is the source.
 * The first call decides for the whole run: an update can replace the file on disk later.
 */
export function cookieEncryptionActive(): Promise<boolean> {
  active ??=
    process.platform === "darwin"
      ? readCookieEncryptionFuse(
          join(
            dirname(process.execPath),
            "..",
            "Frameworks",
            "Electron Framework.framework",
            "Electron Framework"
          )
        )
      : Promise.resolve(false);
  return active;
}
