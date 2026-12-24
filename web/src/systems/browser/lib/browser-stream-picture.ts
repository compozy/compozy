import type {
  BrowserFrameViewport,
  BrowserWireEvent,
  BrowserWireInput,
  FrameMeta,
} from "./browser-wire-messages";

/** The abort reason of a picture that only a new size replaces. The keyboard stays on the page. */
export const PAGE_RESIZED = "page_resized";

type ViewportEvent = Extract<BrowserWireEvent, { type: "viewport" }>;

/** The picture that the operator sees, and the page input that it permits. */
export class BrowserStreamPicture {
  /** The daemon accepts keys that name the size before a change. */
  resizeKeys = false;
  /** The daemon maps a move or a scroll from the size before a change to the new size. */
  resizeMotion = false;
  private paint = new AbortController();
  private painted = false;
  /** The operator saw this document, so its keys do not wait for a picture of the new size. */
  private keysReady = false;
  private meta?: FrameMeta;
  /** Describes the picture on the canvas. A point on the canvas belongs to its size. */
  private drawnMeta?: FrameMeta;
  private page?: BrowserFrameViewport;
  private revision = 0;
  private scale?: number;

  /** Ends when the next picture belongs to another size or document. */
  get signal() {
    return this.paint.signal;
  }
  get shown() {
    return this.painted;
  }
  get viewport() {
    return this.page;
  }

  /** Names the page size that the input was made for. */
  stamp({ type }: BrowserWireInput) {
    const meta = type === "mouse" || type === "wheel" ? this.drawnMeta : this.meta;
    if (!meta) return;
    // The point of a passive scroll follows the tab, which has the newest size before its picture.
    const revision = type === "passive_action" ? this.revision || meta.revision : meta.revision;
    return { revision, generation: meta.generation };
  }

  invalidate({ resized = false } = {}) {
    const keepsKeys = resized && this.resizeKeys;
    this.paint.abort(keepsKeys ? PAGE_RESIZED : undefined);
    this.paint = new AbortController();
    this.painted = false;
    if (!keepsKeys) this.keysReady = false;
  }

  /** The next connection starts without a picture. */
  reset() {
    this.invalidate();
    this.resizeKeys = false;
    this.resizeMotion = false;
    this.meta = undefined;
    this.drawnMeta = undefined;
    this.page = undefined;
    this.revision = 0;
    this.scale = undefined;
  }

  drawn() {
    this.painted = true;
    this.keysReady = true;
    this.drawnMeta = this.meta;
  }

  failed() {
    this.painted = false;
    this.keysReady = false;
  }

  /** Returns false for a viewport that is older than the present one. */
  resize({ viewport, width, height, zoom, revision, scale }: ViewportEvent) {
    if (revision !== undefined && revision < this.revision) return false;
    // The preview keeps its configured size. Input follows the page in CSS pixels.
    const page = width && height ? { ...viewport, width, height } : viewport;
    this.page = zoom ? { ...page, zoom } : page;
    this.revision = revision ?? 0;
    this.scale = scale;
    this.invalidate({ resized: true });
    return true;
  }

  /** Takes the description of the next picture. Returns true when it ends the present one. */
  announce(next: FrameMeta) {
    const previous = this.meta;
    const resized = next.generation === previous?.generation;
    if (
      (this.revision > 0 && next.revision !== this.revision) ||
      (this.scale !== undefined && next.scale !== this.scale) ||
      (previous && next.generation < previous.generation)
    ) {
      this.invalidate({ resized });
      // The announced picture is old, so nothing can show it.
      this.paint.abort();
      return true;
    }
    const replaces =
      this.paint.signal.aborted ||
      (previous !== undefined &&
        (next.revision !== previous.revision ||
          next.generation !== previous.generation ||
          next.scale !== previous.scale));
    if (replaces) this.invalidate({ resized });
    this.meta = next;
    return replaces;
  }

  accepts(input: BrowserWireInput) {
    if (this.painted) return true;
    if (!this.keysReady) return false;
    if (input.type === "text" || input.type === "key") return true;
    // A press waits for the picture of the new size, because its target can move.
    const motion =
      input.type === "mouse"
        ? input.action === "mouseMoved" && !input.buttons
        : input.type === "wheel" || input.type === "passive_action";
    return motion && this.resizeMotion;
  }
}
