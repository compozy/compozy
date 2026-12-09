import { describe, expect, it, vi } from "vitest";

import type { LoopExecutionResultPage } from "../../types";
import {
  RESULT_PAGE_BYTES,
  decodeUtf8ResultPages,
  loadedResultBytes,
  saveExecutionResultToFile,
} from "../loop-execution-result";

function bytesToBase64(bytes: Uint8Array): string {
  let binary = "";
  for (const byte of bytes) binary += String.fromCharCode(byte);
  return btoa(binary);
}

function makePage(
  bytes: Uint8Array,
  offset: number,
  totalBytes: number,
  eof: boolean
): LoopExecutionResultPage {
  return {
    offset,
    next_offset: offset + bytes.byteLength,
    total_bytes: totalBytes,
    eof,
    data_base64: bytesToBase64(bytes),
  };
}

describe("decodeUtf8ResultPages", () => {
  it("Should decode 2-byte, 3-byte, and 4-byte UTF-8 characters split across page boundaries", () => {
    // café (é = 2 bytes), 日本 (日 = 3 bytes), 🚀 (4 bytes)
    const source = "café 日本 🚀 done";
    const encoded = new TextEncoder().encode(source);
    // Deliberately cut inside the 2-byte, 3-byte, and 4-byte UTF-8 sequences.
    const cuts = [0, 4, 7, 13, 15, encoded.byteLength];
    const pages: LoopExecutionResultPage[] = [];
    for (let i = 0; i < cuts.length - 1; i += 1) {
      const slice = encoded.slice(cuts[i], cuts[i + 1]);
      pages.push(makePage(slice, cuts[i], encoded.byteLength, i === cuts.length - 2));
    }

    expect(decodeUtf8ResultPages(pages)).toBe(source);
    expect(loadedResultBytes(pages)).toBe(encoded.byteLength);
  });

  it("Should buffer trailing incomplete UTF-8 bytes while more pages remain unread", () => {
    const encoded = new TextEncoder().encode("hello 🚀");
    const partial = encoded.slice(0, encoded.byteLength - 2);
    const decoded = decodeUtf8ResultPages([makePage(partial, 0, encoded.byteLength, false)]);

    expect(decoded).toBe("hello ");
  });
});

describe("saveExecutionResultToFile", () => {
  it("Should stream every page through showSaveFilePicker until EOF", async () => {
    const written: Uint8Array[] = [];
    const close = vi.fn(async () => {});
    const write = vi.fn(async (chunk: Uint8Array<ArrayBuffer>) => {
      written.push(new Uint8Array(chunk));
    });
    const showSaveFilePicker = vi.fn(async () => ({
      name: "review-attempt-1.txt",
      createWritable: async () => ({ write, close, abort: vi.fn() }),
    }));

    const full = new TextEncoder().encode("part-one|part-two");
    const part1 = full.slice(0, 9);
    const part2 = full.slice(9);
    const readPage = vi
      .fn()
      .mockResolvedValueOnce(makePage(part1, 0, full.byteLength, false))
      .mockResolvedValueOnce(makePage(part2, 9, full.byteLength, true));

    const outcome = await saveExecutionResultToFile({
      fileName: "review-attempt-1.txt",
      readPage,
      showSaveFilePicker,
    });

    expect(outcome).toEqual({
      status: "saved",
      fileName: "review-attempt-1.txt",
      bytesWritten: full.byteLength,
      totalBytes: full.byteLength,
      via: "picker",
    });
    expect(readPage).toHaveBeenCalledTimes(2);
    expect(readPage).toHaveBeenNthCalledWith(1, 0, RESULT_PAGE_BYTES, undefined);
    expect(readPage).toHaveBeenNthCalledWith(2, 9, RESULT_PAGE_BYTES, undefined);
    expect(close).toHaveBeenCalledTimes(1);

    const combined = new Uint8Array(written.reduce((sum, chunk) => sum + chunk.byteLength, 0));
    let cursor = 0;
    for (const chunk of written) {
      combined.set(chunk, cursor);
      cursor += chunk.byteLength;
    }
    expect(new TextDecoder().decode(combined)).toBe("part-one|part-two");
  });

  it("Should keep the partial file on disk and report incomplete when a mid-stream read fails", async () => {
    const close = vi.fn(async () => {});
    const write = vi.fn(async () => {});
    const showSaveFilePicker = vi.fn(async () => ({
      name: "review-attempt-1.txt",
      createWritable: async () => ({ write, close, abort: vi.fn() }),
    }));

    const chunk1 = new TextEncoder().encode("first-page");
    const readPage = vi
      .fn()
      .mockResolvedValueOnce(makePage(chunk1, 0, 100, false))
      .mockRejectedValueOnce(new Error("connection dropped"));

    const outcome = await saveExecutionResultToFile({
      fileName: "review-attempt-1.txt",
      readPage,
      showSaveFilePicker,
    });

    expect(outcome).toEqual({
      status: "incomplete",
      fileName: "review-attempt-1.txt",
      bytesWritten: chunk1.byteLength,
      totalBytes: 100,
      via: "picker",
      partialSaved: true,
      error: "connection dropped",
    });
    expect(write).toHaveBeenCalledTimes(1);
    expect(close).toHaveBeenCalledTimes(1);
  });

  it("Should report canceled when the user dismisses the save file picker", async () => {
    const abortError = new Error("User aborted");
    abortError.name = "AbortError";
    const showSaveFilePicker = vi.fn(async () => {
      throw abortError;
    });

    const readPage = vi.fn();
    const outcome = await saveExecutionResultToFile({
      fileName: "review-attempt-1.txt",
      readPage,
      showSaveFilePicker,
    });

    expect(outcome).toEqual({ status: "canceled" });
    expect(readPage).not.toHaveBeenCalled();
  });

  it("Should fall back to Blob download and deliver partial bytes when reading fails midway", async () => {
    const triggerBlobDownload = vi.fn();
    const chunk1 = new TextEncoder().encode("partial-output");
    const readPage = vi
      .fn()
      .mockResolvedValueOnce(makePage(chunk1, 0, 200, false))
      .mockRejectedValueOnce(new Error("daemon disconnected"));

    const outcome = await saveExecutionResultToFile({
      fileName: "review-attempt-2.json",
      readPage,
      showSaveFilePicker: null,
      triggerBlobDownload,
    });

    expect(outcome).toEqual({
      status: "incomplete",
      fileName: "review-attempt-2.json",
      bytesWritten: chunk1.byteLength,
      totalBytes: 200,
      via: "download",
      partialSaved: true,
      error: "daemon disconnected",
    });
    expect(triggerBlobDownload).toHaveBeenCalledTimes(1);
    expect(triggerBlobDownload).toHaveBeenCalledWith(expect.any(Blob), "review-attempt-2.json");
  });

  it("Should skip downloading when the first page fails with zero bytes written", async () => {
    const triggerBlobDownload = vi.fn();
    const readPage = vi.fn().mockRejectedValueOnce(new Error("result not found"));

    const outcome = await saveExecutionResultToFile({
      fileName: "review-attempt-1.txt",
      readPage,
      showSaveFilePicker: null,
      triggerBlobDownload,
    });

    expect(outcome).toEqual({
      status: "incomplete",
      fileName: "review-attempt-1.txt",
      bytesWritten: 0,
      totalBytes: null,
      via: "download",
      partialSaved: false,
      error: "result not found",
    });
    expect(triggerBlobDownload).not.toHaveBeenCalled();
  });

  it("Should abort the writable instead of closing when canceled mid-stream", async () => {
    const close = vi.fn(async () => {});
    const abort = vi.fn(async () => {});
    const write = vi.fn(async () => {});
    const showSaveFilePicker = vi.fn(async () => ({
      name: "existing.txt",
      createWritable: async () => ({ write, close, abort }),
    }));
    const controller = new AbortController();
    const chunk1 = new TextEncoder().encode("partial");
    const readPage = vi
      .fn()
      .mockResolvedValueOnce(makePage(chunk1, 0, 100, false))
      .mockImplementationOnce(async () => {
        controller.abort();
        const err = new Error("Aborted");
        err.name = "AbortError";
        throw err;
      });

    const outcome = await saveExecutionResultToFile({
      fileName: "existing.txt",
      readPage,
      signal: controller.signal,
      showSaveFilePicker,
    });

    expect(outcome).toEqual({ status: "canceled" });
    expect(abort).toHaveBeenCalledTimes(1);
    expect(close).not.toHaveBeenCalled();
  });

  it("Should report incomplete when a page stalls without EOF or changes total_bytes", async () => {
    const close = vi.fn(async () => {});
    const abort = vi.fn(async () => {});
    const write = vi.fn(async () => {});
    const showSaveFilePicker = vi.fn(async () => ({
      name: "stalled.txt",
      createWritable: async () => ({ write, close, abort }),
    }));

    const stalledRead = vi.fn().mockResolvedValueOnce({
      offset: 0,
      next_offset: 0,
      total_bytes: 50,
      eof: false,
      data_base64: "",
    });

    const outcome = await saveExecutionResultToFile({
      fileName: "stalled.txt",
      readPage: stalledRead,
      showSaveFilePicker,
    });

    expect(outcome).toMatchObject({
      status: "incomplete",
      bytesWritten: 0,
      partialSaved: false,
    });
    expect(abort).toHaveBeenCalledTimes(1);
    expect(close).not.toHaveBeenCalled();
  });

  it("Should report partialSaved false when closing the partial file fails", async () => {
    const close = vi.fn(async () => {
      throw new Error("disk full");
    });
    const write = vi.fn(async () => {});
    const showSaveFilePicker = vi.fn(async () => ({
      name: "review-attempt-1.txt",
      createWritable: async () => ({ write, close, abort: vi.fn() }),
    }));
    const chunk1 = new TextEncoder().encode("first-page");
    const readPage = vi
      .fn()
      .mockResolvedValueOnce(makePage(chunk1, 0, 100, false))
      .mockRejectedValueOnce(new Error("connection dropped"));

    const outcome = await saveExecutionResultToFile({
      fileName: "review-attempt-1.txt",
      readPage,
      showSaveFilePicker,
    });

    expect(outcome).toMatchObject({
      status: "incomplete",
      bytesWritten: chunk1.byteLength,
      partialSaved: false,
      error: "connection dropped",
    });
    expect(close).toHaveBeenCalledTimes(1);
  });

  it("Should abort the writable and never call close when canceled during the final EOF write", async () => {
    const close = vi.fn(async () => {});
    const abort = vi.fn(async () => {});
    const onProgress = vi.fn();
    const gate: { markStarted?: () => void; release?: () => void } = {};
    const finalWriteStarted = new Promise<void>(resolve => {
      gate.markStarted = resolve;
    });
    const write = vi.fn(
      () =>
        new Promise<void>(resolve => {
          gate.release = resolve;
          gate.markStarted?.();
        })
    );
    const showSaveFilePicker = vi.fn(async () => ({
      name: "final-write-cancel.txt",
      createWritable: async () => ({ write, close, abort }),
    }));
    const controller = new AbortController();
    const payload = new TextEncoder().encode("only-and-final-page");
    const readPage = vi.fn().mockResolvedValueOnce(makePage(payload, 0, payload.byteLength, true));

    const pendingOutcome = saveExecutionResultToFile({
      fileName: "final-write-cancel.txt",
      readPage,
      signal: controller.signal,
      onProgress,
      showSaveFilePicker,
    });

    await finalWriteStarted;
    controller.abort();
    gate.release?.();

    const outcome = await pendingOutcome;

    expect(outcome).toEqual({ status: "canceled" });
    expect(write).toHaveBeenCalledTimes(1);
    expect(abort).toHaveBeenCalledTimes(1);
    expect(close).not.toHaveBeenCalled();
    expect(onProgress).not.toHaveBeenCalled();
  });
});
