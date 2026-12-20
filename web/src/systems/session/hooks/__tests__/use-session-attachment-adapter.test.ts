import { getLocalePreference, setLocalePreference } from "@compozy/i18n";
import { beforeEach, describe, expect, it, vi } from "vitest";

const attachmentApiMocks = vi.hoisted(() => ({
  deleteSessionAttachment: vi.fn(),
  uploadSessionAttachment: vi.fn(),
}));

vi.mock("../../adapters/session-attachment-api", async importOriginal => ({
  ...(await importOriginal<typeof import("../../adapters/session-attachment-api")>()),
  deleteSessionAttachment: attachmentApiMocks.deleteSessionAttachment,
  uploadSessionAttachment: attachmentApiMocks.uploadSessionAttachment,
}));

import { SessionAttachmentApiError } from "../../adapters/session-attachment-api";
import { attachmentsFromPromptMessageParts } from "../../lib/attachment-kinds";
import type { SessionAttachment } from "../../types";
import { SessionAttachmentAdapter } from "../use-session-attachment-adapter";
import { createDeferred } from "@/test/event-recorder";

function pngFile(): File {
  return new File([Uint8Array.of(0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a)], "race.png", {
    type: "image/png",
  });
}

function uploadedAttachment(): SessionAttachment {
  return {
    bytes: 8,
    created_at: "2026-08-15T00:00:00Z",
    height: 10,
    id: `att_${"a".repeat(64)}`,
    kind: "image",
    mime_type: "image/png",
    name: "race.png",
    sha256: "a".repeat(64),
    width: 10,
  };
}

describe("SessionAttachmentAdapter upload removal", () => {
  beforeEach(() => {
    attachmentApiMocks.deleteSessionAttachment.mockReset();
    attachmentApiMocks.uploadSessionAttachment.mockReset();
  });

  it.each([
    { status: 413, message: "File exceeds the server upload limit" },
    { status: 415, message: "PNG, JPEG, WebP, PDF, Markdown, or text" },
    { status: 503, message: "Couldn't save" },
  ])(
    "Should preserve the upload status for HTTP $status in Portuguese",
    async ({ status, message }) => {
      const previous = getLocalePreference();
      try {
        setLocalePreference("pt-BR");
        attachmentApiMocks.uploadSessionAttachment.mockRejectedValue(
          new SessionAttachmentApiError("Upload failed", status)
        );
        const adapter = new SessionAttachmentAdapter({ workspaceId: "ws-a", sessionId: "sess-a" });
        const iterator = adapter.add({ file: pngFile() });
        await iterator.next();
        await expect(iterator.next()).resolves.toMatchObject({
          value: { status: { type: "incomplete", reason: "error", message } },
        });
        await iterator.next();
      } finally {
        setLocalePreference(previous);
      }
    }
  );

  it.each([false, true])(
    "Should remove an uploading tile before next generator read=%s",
    async beforeNextRead => {
      const upload = createDeferred<SessionAttachment>();
      attachmentApiMocks.uploadSessionAttachment.mockReturnValue(upload.promise);
      attachmentApiMocks.deleteSessionAttachment.mockResolvedValue(undefined);
      const adapter = new SessionAttachmentAdapter({ workspaceId: "ws-a", sessionId: "sess-a" });
      const iterator = adapter.add({ file: pngFile() });
      const running = await iterator.next();
      if (running.done)
        throw new Error("attachment upload ended before yielding its pending state");

      const completion = beforeNextRead ? undefined : iterator.next();
      const removal = adapter.remove(running.value);
      // Removal is local: the tile must disappear before its network upload settles.
      await expect(removal).resolves.toBeUndefined();
      const finished = completion ?? iterator.next();
      upload.resolve(uploadedAttachment());

      await expect(finished).resolves.toEqual({ done: true, value: undefined });
      expect(attachmentApiMocks.deleteSessionAttachment).not.toHaveBeenCalled();
    }
  );

  // Invariant: removing a local tile cannot invalidate a shared durable attachment.
  // Owner: attachment adapter; canonical suite: this file. Durable cleanup belongs to retention.
  it.each([false, true])(
    "Should preserve a duplicate after removal across rebuilt adapters=%s",
    async rebuilt => {
      let available = true;
      attachmentApiMocks.uploadSessionAttachment.mockImplementation(async () => {
        available = true;
        return uploadedAttachment();
      });
      attachmentApiMocks.deleteSessionAttachment.mockImplementation(async () => {
        available = false;
      });
      const options = { workspaceId: "ws-a", sessionId: "sess-a" };
      const adapter = new SessionAttachmentAdapter(options);
      const file = pngFile();
      const first = adapter.add({ file });
      await first.next();
      const ready = await first.next();
      const other = rebuilt ? new SessionAttachmentAdapter(options) : adapter;
      const duplicate = other.add({ file });
      await duplicate.next();
      const duplicateReady = await duplicate.next();
      if (ready.done || duplicateReady.done) throw new Error("upload did not become ready");
      await adapter.remove(ready.value);
      const sent = await other.send(duplicateReady.value);
      expect(sent.id).toBe(duplicateReady.value.id);
      expect(attachmentsFromPromptMessageParts(sent.content).map(ref => ref.id)).toEqual([
        uploadedAttachment().id,
      ]);
      expect(available).toBe(true);
    }
  );

  it("Should not resurrect a failed tile after its in-flight upload is removed", async () => {
    const upload = createDeferred<SessionAttachment>();
    const started = createDeferred<void>();
    attachmentApiMocks.uploadSessionAttachment.mockImplementation(() => {
      started.resolve();
      return upload.promise;
    });
    const adapter = new SessionAttachmentAdapter({ workspaceId: "ws-a", sessionId: "sess-a" });
    const iterator = adapter.add({ file: pngFile() });
    const running = await iterator.next();
    if (running.done) throw new Error("attachment upload ended before yielding its pending state");

    const completion = iterator.next();
    await started.promise;
    expect(attachmentApiMocks.uploadSessionAttachment).toHaveBeenCalledOnce();
    const removal = adapter.remove(running.value);
    upload.reject(new Error("upload unavailable"));

    await expect(removal).resolves.toBeUndefined();
    await expect(completion).resolves.toEqual({ done: true, value: undefined });
  });
});
