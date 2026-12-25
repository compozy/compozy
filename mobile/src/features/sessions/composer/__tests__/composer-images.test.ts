import type { PromptAttachmentRef } from "@compozy/client-core";
import {
  AppState,
  Platform,
  type AppStateStatus,
  type NativeEventSubscription,
} from "react-native";

import { ComputerApiError, SUSPENDED_CODE } from "@/data/api-error";
import { createMemoryStore } from "@/data/key-value-store";
import type { PreparedImage } from "@/data/sessions";

import { canSendDraft, ComposerStore, MAX_IMAGE_BYTES } from "../composer-store";
import { findInterruptedPick, takeInterruptedPick, withPickMark } from "../interrupted-pick";
import { discardImage, prepareImage } from "../prepare-image";

const PICKED = { uri: "file:///photos/camera.jpg", width: 4032, height: 3024 };
const ENCODED = "file:///cache/encoded.jpg";

/** The phone's files. The native modules are the boundary of this test. */
const mockFiles = new Map<string, Uint8Array>();
const mockEncoded = { bytes: new Uint8Array() };

jest.mock("expo-file-system", () => ({
  File: class {
    private readonly uri: string;
    constructor(uri: string) {
      this.uri = uri;
    }
    async bytes() {
      return mockFiles.get(this.uri);
    }
    async write(bytes: Uint8Array) {
      mockFiles.set(this.uri, bytes);
    }
    delete() {
      mockFiles.delete(this.uri);
    }
  },
}));

jest.mock("expo-image-manipulator", () => ({
  SaveFormat: { JPEG: "jpeg" },
  ImageManipulator: {
    manipulate: () => ({
      resize: () => undefined,
      renderAsync: async () => ({
        saveAsync: async () => {
          mockFiles.set("file:///cache/encoded.jpg", mockEncoded.bytes);
          return { uri: "file:///cache/encoded.jpg", width: 2048, height: 1536 };
        },
      }),
    }),
  },
}));

const ascii = (text: string) => [...text].map(char => char.charCodeAt(0));

function segment(marker: number, data: number[]): number[] {
  const length = data.length + 2;
  return [0xff, marker, length >> 8, length & 0xff, ...data];
}

const JFIF = segment(0xe0, ascii("JFIF\0"));
const GPS_EXIF = segment(0xe1, ascii("Exif\0\0GPSLatitude 19.4326"));
const IMAGE_DATA = [0xff, 0xda, 0x00, 0x02, 0x11, 0x22, 0xff, 0xd9];

const jpeg = (...parts: number[][]) => Uint8Array.from([0xff, 0xd8, ...parts.flat()]);

const ATTACHMENT: PromptAttachmentRef = {
  id: "att_1",
  name: "photo.jpg",
  kind: "image",
  mime_type: "image/jpeg",
  bytes: 1,
  sha256: "",
  width: 2048,
  height: 1536,
};

function createComposer(upload: (image: PreparedImage) => Promise<PromptAttachmentRef>) {
  let id = 0;
  return new ComposerStore({
    prepare: prepareImage,
    upload,
    discard: discardImage,
    createId: () => `img_${++id}`,
  });
}

/** Resolves when no image is on its way. */
async function settled(composer: ComposerStore) {
  for (let turn = 0; turn < 20; turn += 1) await Promise.resolve();
  return composer.getSnapshot();
}

beforeEach(() => {
  mockFiles.clear();
  mockFiles.set(PICKED.uri, jpeg(JFIF, GPS_EXIF, IMAGE_DATA));
  // Some system encoders write an EXIF block of their own.
  mockEncoded.bytes = jpeg(JFIF, GPS_EXIF, IMAGE_DATA);
});

afterEach(() => {
  jest.restoreAllMocks();
});

describe("composer images (UT-055)", () => {
  it("Should upload a camera photo as a JPEG without EXIF and delete the original", async () => {
    const uploaded: Uint8Array[] = [];
    const composer = createComposer(async image => {
      uploaded.push(mockFiles.get(image.uri)!);
      return ATTACHMENT;
    });
    composer.addImages([PICKED]);
    await settled(composer);

    expect(uploaded).toEqual([jpeg(JFIF, IMAGE_DATA)]);
    expect(mockFiles.has(PICKED.uri)).toBe(false);
  });

  it("Should enable send with an image and no text, only after its upload", async () => {
    let finish: (ref: PromptAttachmentRef) => void = () => undefined;
    const composer = createComposer(() => new Promise(resolve => (finish = resolve)));
    composer.addImages([PICKED]);
    await settled(composer);
    expect(canSendDraft(composer.getSnapshot())).toBe(false);

    finish(ATTACHMENT);
    await settled(composer);
    expect(canSendDraft(composer.getSnapshot())).toBe(true);
    expect(composer.take()).toMatchObject({ text: "", attachments: [ATTACHMENT] });
  });

  it("Should refuse an image that is too large after the new encoding", async () => {
    mockEncoded.bytes = jpeg(
      JFIF,
      IMAGE_DATA,
      Array.from({ length: MAX_IMAGE_BYTES }, () => 0)
    );
    const upload = jest.fn(async () => ATTACHMENT);
    const composer = createComposer(upload);
    composer.addImages([PICKED]);
    const { images, notice } = await settled(composer);

    expect(upload).not.toHaveBeenCalled();
    expect(images).toEqual([]);
    expect(notice).toBe("too_large");
    expect(mockFiles.has(ENCODED)).toBe(false);
  });

  it.each([
    [413, "attachment_too_large", "too_large"],
    [403, "attachment_type_not_allowed_for_device_kind", "refused_type"],
  ])("Should remove the image when the computer answers %i", async (status, code, reason) => {
    const composer = createComposer(async () => {
      throw new ComputerApiError({ status, code });
    });
    composer.setText("What is this?");
    composer.addImages([PICKED]);
    const { images, notice } = await settled(composer);

    expect(images).toEqual([]);
    expect(notice).toBe(reason);
    expect(canSendDraft(composer.getSnapshot())).toBe(true);
  });

  it("Should keep an image after a lost connection and send it after a retry", async () => {
    const upload = jest
      .fn<Promise<PromptAttachmentRef>, [PreparedImage]>()
      .mockRejectedValueOnce(new Error("offline"))
      .mockResolvedValueOnce(ATTACHMENT);
    const composer = createComposer(upload);
    composer.addImages([PICKED]);
    const failed = await settled(composer);
    expect(failed).toMatchObject({
      images: [{ status: "failed" }],
      notice: "upload_failed",
    });
    expect(canSendDraft(composer.getSnapshot())).toBe(false);

    composer.retryImage(failed.images[0]!.id);
    await settled(composer);
    expect(canSendDraft(composer.getSnapshot())).toBe(true);
  });

  it("Should upload an image again when the app returns from the background", async () => {
    const listeners = new Set<(status: AppStateStatus) => void>();
    jest.replaceProperty(AppState, "currentState", "background");
    jest.spyOn(AppState, "addEventListener").mockImplementation((_event, listener) => {
      listeners.add(listener);
      return { remove: () => listeners.delete(listener) } as unknown as NativeEventSubscription;
    });
    const upload = jest
      .fn<Promise<PromptAttachmentRef>, [PreparedImage]>()
      .mockRejectedValueOnce(new ComputerApiError({ status: 0, code: SUSPENDED_CODE }))
      .mockResolvedValueOnce(ATTACHMENT);
    const composer = createComposer(upload);
    composer.addImages([PICKED]);
    expect(await settled(composer)).toMatchObject({
      images: [{ status: "uploading" }],
      notice: null,
    });

    for (const listener of listeners) listener("active");
    await settled(composer);
    expect(upload).toHaveBeenCalledTimes(2);
    expect(canSendDraft(composer.getSnapshot())).toBe(true);
    expect(listeners.size).toBe(0);
  });
});

describe("a picker behind which Android ended the app", () => {
  const session = { computerId: "cmp_1", workspaceId: "ws_1", sessionId: "ses_1" };

  beforeEach(() => {
    jest.replaceProperty(Platform, "OS", "android");
  });

  it("Should give its photo once, and only to the session that opened it", () => {
    const store = createMemoryStore();
    // The picker never answers this launch of the app.
    void withPickMark(store, session, () => new Promise(() => undefined));

    expect(findInterruptedPick(store)).toBe(true);
    expect(takeInterruptedPick(store, { ...session, sessionId: "ses_2" })).toBe(false);
    expect(takeInterruptedPick(store, session)).toBe(true);
    expect(takeInterruptedPick(store, session)).toBe(false);
    // The next launch has no reason to keep the file.
    expect(findInterruptedPick(store)).toBe(false);
  });

  it("Should leave no mark after a picker that answered", async () => {
    const store = createMemoryStore();
    await withPickMark(store, session, async () => "picked");
    const failed = withPickMark(store, session, () => Promise.reject(new Error("no camera")));
    await expect(failed).rejects.toThrow("no camera");
    expect(findInterruptedPick(store)).toBe(false);
  });
});
