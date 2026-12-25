import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/loops";
import type { LoopExecutionResultPage } from "../types";

export const RESULT_PAGE_BYTES = 64 * 1024;

/** Decodes a base64 string into its exact byte sequence. */
export function decodeBase64Bytes(base64: string): Uint8Array<ArrayBuffer> {
  const cleaned = base64.replace(/\s+/g, "");
  if (cleaned.length === 0) return new Uint8Array(new ArrayBuffer(0));
  const binary = atob(cleaned);
  const bytes = new Uint8Array(new ArrayBuffer(binary.length));
  for (let index = 0; index < binary.length; index += 1) {
    bytes[index] = binary.charCodeAt(index);
  }
  return bytes;
}

/**
 * Decodes contiguous 64 KiB result pages into UTF-8 text without corrupting multi-byte
 * characters split across page boundaries. Incomplete trailing sequences stay buffered
 * while `page.eof` is false and flush cleanly when the final page arrives.
 */
export function decodeUtf8ResultPages(pages: readonly LoopExecutionResultPage[]): string {
  if (pages.length === 0) return "";
  const decoder = new TextDecoder("utf-8", { fatal: false });
  let text = "";
  for (const page of pages) {
    const bytes = decodeBase64Bytes(page.data_base64);
    text += decoder.decode(bytes, { stream: !page.eof });
  }
  return text;
}

/** Exact bytes covered across loaded result pages. */
export function loadedResultBytes(pages: readonly LoopExecutionResultPage[]): number {
  const last = pages[pages.length - 1];
  if (!last) return 0;
  return last.next_offset;
}

export interface SaveExecutionResultProgress {
  bytesWritten: number;
  totalBytes: number | null;
}

export type SaveExecutionResultOutcome =
  | {
      status: "saved";
      fileName: string;
      bytesWritten: number;
      totalBytes: number;
      via: "picker" | "download";
    }
  | {
      status: "incomplete";
      fileName: string;
      bytesWritten: number;
      totalBytes: number | null;
      via: "picker" | "download";
      partialSaved: boolean;
      error: string;
    }
  | { status: "canceled" };

export interface SaveFilePickerWritable {
  write: (chunk: Uint8Array<ArrayBuffer>) => Promise<void>;
  close: () => Promise<void>;
  abort?: () => Promise<void>;
}

export interface SaveFilePickerHandle {
  name?: string;
  createWritable: () => Promise<SaveFilePickerWritable>;
}

export type ShowSaveFilePicker = (options?: {
  suggestedName?: string;
  types?: Array<{ description?: string; accept: Record<string, string[]> }>;
}) => Promise<SaveFilePickerHandle>;

export interface SaveExecutionResultOptions {
  fileName: string;
  readPage: (
    offset: number,
    limit: number,
    signal?: AbortSignal
  ) => Promise<LoopExecutionResultPage>;
  signal?: AbortSignal;
  onProgress?: (progress: SaveExecutionResultProgress) => void;
  /** Override for File System Access API streaming (used by tests and supporting browsers). */
  showSaveFilePicker?: ShowSaveFilePicker | null;
  /** Override for Blob fallback download (used by tests). */
  triggerBlobDownload?: (blob: Blob, fileName: string) => void;
}

function browserSaveFilePicker(): ShowSaveFilePicker | null {
  if (typeof window === "undefined") return null;
  const candidate = (window as unknown as { showSaveFilePicker?: unknown }).showSaveFilePicker;
  return typeof candidate === "function" ? (candidate as ShowSaveFilePicker) : null;
}

function clickDownloadAnchor(objectUrl: string, fileName: string): void {
  const anchor = document.createElement("a");
  anchor.href = objectUrl;
  anchor.download = fileName;
  anchor.rel = "noopener";
  anchor.style.display = "none";
  document.body.append(anchor);
  try {
    anchor.click();
  } finally {
    anchor.remove();
  }
}

function triggerObjectUrlDownload(blob: Blob, fileName: string): void {
  const objectUrl = URL.createObjectURL(blob);
  clickDownloadAnchor(objectUrl, fileName);
  setTimeout(() => {
    URL.revokeObjectURL(objectUrl);
  }, 1_000);
}

function defaultBlobDownload(blob: Blob, fileName: string): void {
  if (typeof document === "undefined" || typeof URL === "undefined") return;
  triggerObjectUrlDownload(blob, fileName);
}

function isAbortError(error: unknown): boolean {
  return (
    (error instanceof DOMException && error.name === "AbortError") ||
    (error instanceof Error && error.name === "AbortError")
  );
}

function errorMessage(error: unknown, locale = getLocale()): string {
  return error instanceof Error && error.message
    ? error.message
    : m.loops_could_not_read_the_next_page({}, { locale });
}

async function abortWritable(writable: SaveFilePickerWritable | null): Promise<void> {
  if (!writable || typeof writable.abort !== "function") return;
  await writable.abort().catch(() => undefined);
}

function validateResultPage(
  page: LoopExecutionResultPage,
  offset: number,
  limit: number,
  decodedLength: number,
  expectedTotalBytes: number | null,
  locale = getLocale()
): void {
  if (expectedTotalBytes !== null && page.total_bytes !== expectedTotalBytes) {
    throw new Error(m.loops_execution_result_size_changed_during_download({}, { locale }));
  }
  if (
    page.offset !== offset ||
    page.total_bytes < 0 ||
    page.next_offset < offset ||
    page.next_offset > page.total_bytes ||
    page.next_offset - offset !== decodedLength ||
    decodedLength > limit ||
    page.eof !== (page.next_offset === page.total_bytes) ||
    (!page.eof && decodedLength === 0)
  ) {
    throw new Error(m.loops_invalid_execution_result_page_offsets_or_eof({}, { locale }));
  }
}

/**
 * Streams every 64 KiB page of an execution result from offset 0 to EOF directly to disk
 * (`showSaveFilePicker`) or falls back to a browser Blob download. Explicit cancellation aborts
 * the picker writable without overwriting the target file; when a read fails midway, whatever
 * bytes were already received are kept/downloaded and `partialSaved` is reported only after the
 * save finishes cleanly.
 */
export async function saveExecutionResultToFile({
  fileName,
  readPage,
  signal,
  onProgress,
  showSaveFilePicker,
  triggerBlobDownload = defaultBlobDownload,
}: SaveExecutionResultOptions): Promise<SaveExecutionResultOutcome> {
  const picker = showSaveFilePicker === undefined ? browserSaveFilePicker() : showSaveFilePicker;
  let writable: SaveFilePickerWritable | null = null;
  let chosenName = fileName;
  const via: "picker" | "download" = picker ? "picker" : "download";

  if (picker) {
    try {
      const handle = await picker({
        suggestedName: fileName,
        types: [
          {
            description: m.loops_execution_result({}, { locale: getLocale() }),
            accept: { "text/plain": [".txt", ".json"] },
          },
        ],
      });
      if (handle.name) chosenName = handle.name;
      writable = await handle.createWritable();
    } catch (error) {
      if (isAbortError(error)) return { status: "canceled" };
      // Picker failed before writing anything; fall through to Blob download below.
      writable = null;
    }
  }

  if (signal?.aborted) {
    await abortWritable(writable);
    return { status: "canceled" };
  }

  const actualVia: "picker" | "download" = writable ? "picker" : "download";
  const chunks: Uint8Array<ArrayBuffer>[] = [];
  let offset = 0;
  let bytesWritten = 0;
  let totalBytes: number | null = null;
  let reachedEof = false;

  try {
    for (;;) {
      if (signal?.aborted) {
        await abortWritable(writable);
        return { status: "canceled" };
      }
      const page = await readPage(offset, RESULT_PAGE_BYTES, signal);
      if (signal?.aborted) {
        await abortWritable(writable);
        return { status: "canceled" };
      }
      const chunk = decodeBase64Bytes(page.data_base64);
      validateResultPage(page, offset, RESULT_PAGE_BYTES, chunk.byteLength, totalBytes);
      totalBytes = page.total_bytes;
      if (chunk.byteLength > 0) {
        if (writable) {
          await writable.write(chunk);
          if (signal?.aborted) {
            await abortWritable(writable);
            return { status: "canceled" };
          }
        } else {
          chunks.push(chunk);
        }
        bytesWritten += chunk.byteLength;
      }
      if (signal?.aborted) {
        await abortWritable(writable);
        return { status: "canceled" };
      }
      onProgress?.({ bytesWritten, totalBytes });
      if (signal?.aborted) {
        await abortWritable(writable);
        return { status: "canceled" };
      }
      if (page.eof) {
        reachedEof = true;
        break;
      }
      offset = page.next_offset;
    }

    if (!reachedEof || (totalBytes !== null && bytesWritten !== totalBytes)) {
      throw new Error(
        m.loops_execution_result_stream_ended_before_eof({}, { locale: getLocale() })
      );
    }

    if (signal?.aborted) {
      await abortWritable(writable);
      return { status: "canceled" };
    }

    if (writable) {
      await writable.close();
    } else {
      triggerBlobDownload(new Blob(chunks, { type: "text/plain;charset=utf-8" }), chosenName);
    }
    return {
      status: "saved",
      fileName: chosenName,
      bytesWritten,
      totalBytes: totalBytes ?? bytesWritten,
      via: actualVia,
    };
  } catch (error) {
    if (signal?.aborted || isAbortError(error)) {
      await abortWritable(writable);
      return { status: "canceled" };
    }
    let partialSaved = false;
    if (writable) {
      if (bytesWritten > 0) {
        // Closing keeps the partial file on disk as specified in `_uiux.md` S5,
        // and `partialSaved` is reported only when close succeeds.
        try {
          await writable.close();
          partialSaved = true;
        } catch {
          partialSaved = false;
        }
      } else {
        await abortWritable(writable);
      }
    } else if (bytesWritten > 0) {
      try {
        triggerBlobDownload(new Blob(chunks, { type: "text/plain;charset=utf-8" }), chosenName);
        partialSaved = true;
      } catch {
        partialSaved = false;
      }
    }
    return {
      status: "incomplete",
      fileName: chosenName,
      bytesWritten,
      totalBytes,
      via: actualVia === "picker" ? via : "download",
      partialSaved,
      error: errorMessage(error),
    };
  }
}
