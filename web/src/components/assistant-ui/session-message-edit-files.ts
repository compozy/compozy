import type { SessionMessageFile } from "@/systems/session/lib/session-attachment-items";

/**
 * Puts the files of an edited message back in the composer, in their order. Returns the names of
 * the files that could not come back, or null when the edit ended while they loaded.
 */
export async function restageMessageFiles(
  files: readonly SessionMessageFile[],
  read: (file: SessionMessageFile) => Promise<File>,
  stage: (file: File) => Promise<void>,
  isCurrent: () => boolean
): Promise<string[] | null> {
  const loaded = await Promise.all(
    files.map(async source => ({
      name: source.filename,
      file: await read(source).catch(() => null),
    }))
  );
  if (!isCurrent()) return null;
  // A file that uploads but fails keeps its tile, with its own reason and Retry.
  await Promise.allSettled(loaded.flatMap(({ file }) => (file ? [stage(file)] : [])));
  return loaded.flatMap(({ name, file }) => (file ? [] : [name]));
}
