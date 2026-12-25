import { canSendPrompt, type PromptAttachmentRef } from "@compozy/client-core";
import { AppState } from "react-native";

import { isSuspended, toComputerApiError } from "@/data/api-error";
import type { PreparedImage } from "@/data/sessions";

import { MAX_IMAGES, type ComposerNotice } from "./composer-notice";
import type { PickedImage } from "./prepare-image";

export interface ComposerImage {
  id: string;
  /** The picked photo, then the encoded copy that goes to the computer. */
  uri: string;
  status: "preparing" | "uploading" | "ready" | "failed";
}

export interface ComposerState {
  text: string;
  /** A part of the transcript that goes with the message. */
  quote: string | null;
  images: readonly ComposerImage[];
  notice: ComposerNotice | null;
  /** The queued message in the field. The draft of the next message waits behind it. */
  editing: QueuedEdit | null;
}

export interface QueuedEdit {
  entryId: string;
  /** The draft's text. It comes back when the edit ends. */
  draftText: string;
  saving: boolean;
}

/** What one tap on send takes from the composer. */
export interface ComposerDraft {
  text: string;
  quote?: string | null;
  attachments: PromptAttachmentRef[];
  /** Local URIs for the message while it is on its way. */
  imageUris: string[];
}

/**
 * Keeps the typed text across restarts of the app. A quote and the images stay in memory, because
 * no transcript content goes to disk (Business Rule 35).
 */
export interface DraftStorage {
  read(): string;
  /** An empty text removes the draft. */
  write(text: string): void;
}

export interface ComposerDeps {
  prepare(image: PickedImage): Promise<PreparedImage>;
  upload(image: PreparedImage): Promise<PromptAttachmentRef>;
  discard(uri: string): void;
  createId(): string;
  drafts?: DraftStorage;
}

/** Default `max_file_bytes` of a computer. A computer with a lower limit refuses with a 413. */
export const MAX_IMAGE_BYTES = 10 * 1024 * 1024;

const REFUSED_TYPE_CODE = "attachment_type_not_allowed_for_device_kind";

interface ImageWork {
  /** The encoded copy on the phone. */
  uri: string | null;
  /** What the upload sends. A restored image is on the computer already. */
  upload: PreparedImage | null;
  ref: PromptAttachmentRef | null;
}

/** Send needs text, a quote, or an image, and every image on the computer (US-014.EC-2). */
export function canSendDraft({ text, quote, images, editing }: ComposerState): boolean {
  if (editing) return !editing.saving && text.trim() !== "";
  return (
    canSendPrompt(text || (quote ?? ""), images) && images.every(image => image.status === "ready")
  );
}

/** Puts texts below each other and leaves the empty ones out. */
export function joinText(...parts: readonly string[]): string {
  return parts.filter(part => part.trim()).join("\n\n");
}

/** The message that the agent reads: the quote as a markdown quote, then the text. */
export function draftPrompt({ text, quote }: Pick<ComposerDraft, "text" | "quote">): string {
  const body = text.trim();
  if (!quote) return body;
  const quoted = quote
    .split(/\r?\n/)
    .map(line => (line ? `> ${line}` : ">"))
    .join("\n");
  // An agent reads a command only at the start of the message.
  const parts = body.startsWith("/") ? [body, quoted] : [quoted, body];
  return parts.filter(Boolean).join("\n\n");
}

/** Runs `work` now when the app is active, and otherwise when it returns. */
function inForeground(work: () => void) {
  if (AppState.currentState === "active") {
    work();
    return;
  }
  const subscription = AppState.addEventListener("change", state => {
    if (state !== "active") return;
    subscription.remove();
    work();
  });
}

/** The draft of one session: its text, and its images from the pick to the upload (US-014.AC-3). */
export class ComposerStore {
  private state: ComposerState;
  private readonly work = new Map<string, ImageWork>();
  private readonly listeners = new Set<() => void>();

  constructor(private readonly deps: ComposerDeps) {
    this.state = {
      text: deps.drafts?.read() ?? "",
      quote: null,
      images: [],
      notice: null,
      editing: null,
    };
  }

  subscribe = (listener: () => void) => {
    this.listeners.add(listener);
    return () => {
      this.listeners.delete(listener);
    };
  };

  getSnapshot = () => this.state;

  setText = (text: string) => {
    this.set({ text });
    if (!this.state.editing) this.deps.drafts?.write(text);
  };

  /** Puts a queued message in the field. The draft waits, with its quote and its images. */
  startEdit = (entryId: string, text: string) => {
    const draftText = this.state.editing?.draftText ?? this.state.text;
    this.set({ text, notice: null, editing: { entryId, draftText, saving: false } });
  };

  setSaving = (saving: boolean) => {
    if (this.state.editing) this.set({ editing: { ...this.state.editing, saving } });
  };

  /** Puts the draft back in the field. */
  endEdit = () => {
    if (this.state.editing) this.set({ text: this.state.editing.draftText, editing: null });
  };

  /**
   * The queued message is gone, so its edit has no place to go. The text joins the draft, and the
   * user can send it as a new message.
   */
  releaseEdit = () => {
    const { editing, text } = this.state;
    if (!editing) return;
    this.set({ editing: null });
    this.setText(joinText(editing.draftText, text));
  };

  /** Puts a part of the transcript with the message. A new quote replaces the one before it. */
  setQuote = (quote: string | null) => this.set({ quote: quote?.trim() || null });

  setNotice = (notice: ComposerNotice | null) => this.set({ notice });

  /** Adds picked photos and uploads each one at once, so send does not wait for them later. */
  addImages = (picked: readonly PickedImage[]) => {
    const room = Math.max(0, MAX_IMAGES - this.state.images.length);
    const added = picked.slice(0, room).map(image => ({ image, id: this.deps.createId() }));
    for (const { id } of added) this.work.set(id, { uri: null, upload: null, ref: null });
    this.set({
      notice: picked.length > room ? "too_many" : null,
      images: [
        ...this.state.images,
        ...added.map(({ id, image }) => ({ id, uri: image.uri, status: "preparing" as const })),
      ],
    });
    for (const { id, image } of added) void this.prepare(id, image);
  };

  removeImage = (id: string) => {
    this.drop(id);
    this.set({ notice: null });
  };

  retryImage = (id: string) => {
    this.set({ notice: null });
    void this.upload(id);
  };

  /** Takes the draft for a send and clears the field. The caller owns the local images now. */
  take = (): ComposerDraft | null => {
    if (this.state.editing || !canSendDraft(this.state)) return null;
    const { text, quote, images } = this.state;
    const draft: ComposerDraft = {
      text: text.trim(),
      quote,
      attachments: images.flatMap(({ id }) => this.work.get(id)?.ref ?? []),
      imageUris: images.map(image => image.uri),
    };
    this.work.clear();
    this.set({ text: "", quote: null, images: [], notice: null });
    this.deps.drafts?.write("");
    return draft;
  };

  /**
   * Puts back a draft that the computer refused. False when the user already writes the next
   * message: that one stays, and the caller keeps the refused draft.
   */
  restore = (draft: ComposerDraft): boolean => {
    const { text, quote, images, editing } = this.state;
    if (text || quote || images.length > 0 || editing) return false;
    this.rejoin(draft);
    return true;
  };

  /** Puts a refused draft of an earlier visit before the draft that the field has now. */
  rejoin = (draft: ComposerDraft) => {
    const { text, quote, images } = this.state;
    const returned = draft.imageUris.map((uri, index) => {
      const id = this.deps.createId();
      this.work.set(id, { uri, upload: null, ref: draft.attachments[index] ?? null });
      return { id, uri, status: "ready" as const };
    });
    this.set({
      quote: joinText(draft.quote ?? "", quote ?? "") || null,
      images: [...returned, ...images],
      notice: null,
    });
    this.setText(joinText(draft.text, text));
  };

  /** Deletes the local copies of the images that were not sent. */
  dispose = () => {
    for (const { id } of this.state.images) this.drop(id);
  };

  private async prepare(id: string, picked: PickedImage) {
    let prepared: PreparedImage;
    try {
      prepared = await this.deps.prepare(picked);
    } catch {
      this.deps.discard(picked.uri);
      this.refuse(id, "unreadable");
      return;
    }
    const work = this.work.get(id);
    if (work) {
      work.uri = prepared.uri;
      work.upload = prepared;
      this.patch(id, { uri: prepared.uri });
    } else {
      this.deps.discard(prepared.uri);
    }
    // The picker's copy still has the location of the photo. Nothing reads it from here on.
    this.deps.discard(picked.uri);
    if (!work) return;
    if (prepared.bytes > MAX_IMAGE_BYTES) {
      this.refuse(id, "too_large");
      return;
    }
    await this.upload(id);
  }

  private async upload(id: string) {
    const work = this.work.get(id);
    if (!work?.upload) return;
    this.patch(id, { status: "uploading" });
    try {
      work.ref = await this.deps.upload(work.upload);
      this.patch(id, { status: "ready" });
    } catch (cause) {
      if (!this.work.has(id)) return;
      const error = toComputerApiError(cause);
      // The app went to the background. The upload starts again when it returns.
      if (isSuspended(error)) inForeground(() => void this.upload(id));
      else if (error.status === 413) this.refuse(id, "too_large");
      else if (error.code === REFUSED_TYPE_CODE) this.refuse(id, "refused_type");
      else {
        this.patch(id, { status: "failed" });
        this.set({ notice: "upload_failed" });
      }
    }
  }

  /** Removes an image that the computer can never accept, and says why. */
  private refuse(id: string, notice: ComposerNotice) {
    if (!this.work.has(id)) return;
    this.drop(id);
    this.set({ notice });
  }

  private drop(id: string) {
    const uri = this.work.get(id)?.uri;
    this.work.delete(id);
    if (uri) this.deps.discard(uri);
    this.set({ images: this.state.images.filter(image => image.id !== id) });
  }

  private patch(id: string, change: Partial<ComposerImage>) {
    this.set({
      images: this.state.images.map(image => (image.id === id ? { ...image, ...change } : image)),
    });
  }

  private set(change: Partial<ComposerState>) {
    this.state = { ...this.state, ...change };
    for (const listener of this.listeners) listener();
  }
}
