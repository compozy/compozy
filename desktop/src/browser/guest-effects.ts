import type { WebContents } from "electron";

import type { GuestPolicy } from "./browser-session";
import { GuestGestures, type PageCause } from "./guest-gestures";
import type { DesktopCapability } from "./uds-transport";

/** The daemon ends the relay of the complete window after a longer address. */
const addressLimit = 8192;

interface EffectsHost {
  capabilities: ReadonlySet<DesktopCapability>;
  emit: (type: string, data: Record<string, unknown>) => void;
  /** An older daemon cannot open a page for this app, so the web shell asks the operator. */
  ask: (url: string) => void;
  /** The tab keeps nothing after it closes, so only a direct request saves a file. */
  isPrivate: boolean;
}

type PageEffects = Pick<GuestPolicy, "open" | "dependent" | "dependents" | "pressed">;

/** New pages, dependent windows, downloads and sound of one page, each with its cause. */
export class GuestEffects implements PageEffects {
  readonly gestures: GuestGestures;
  readonly #host: EffectsHost;

  constructor(contents: WebContents, host: EffectsHost) {
    const { capabilities, emit } = host;
    this.#host = host;
    this.gestures = new GuestGestures(gesture => {
      if (capabilities.has("gesture")) emit("gesture", gesture);
    });
    if (capabilities.has("audio_state"))
      contents.on("audio-state-changed", ({ audible }) => emit("audible", { audible }));
  }

  readonly pressed = () => this.gestures.operatorPressed(true);

  /** An independent page. The daemon opens its tab, or marks it as blocked. */
  readonly open = (url: string, foreground: boolean) => {
    const { capabilities, ask } = this.#host;
    if (!capabilities.has("page_open")) return ask(url);
    this.#report(url, foreground, this.gestures.claim("page"));
  };

  #report(url: string, foreground: boolean, cause: PageCause) {
    if (Buffer.byteLength(url) > addressLimit) return;
    this.#host.emit("page_open", { url, foreground, document: this.gestures.document, ...cause });
  }

  /** Whether the page can open a window that keeps the relation to it. */
  readonly dependent = (url: string, replayable: boolean): boolean => {
    if (!this.#host.capabilities.has("page_open")) return true;
    const { cause } = this.gestures.claim("page");
    // The operator can open a blocked address later, but not a form that lost its data.
    if (cause === "unknown" && replayable) this.#report(url, false, { cause });
    return cause === "operator";
  };

  readonly dependents = (count: number) => {
    const { capabilities, emit } = this.#host;
    if (capabilities.has("dependent_window"))
      emit("dependent_window", { count, document: this.gestures.document });
  };

  /** Whether the next file waits for the operator, and does not go to the Downloads folder. */
  keepsDownload(): boolean {
    const { capabilities, isPrivate } = this.#host;
    if (!capabilities.has("gesture")) return false;
    const { cause, gesture_id } = this.gestures.claim("download");
    return cause !== "operator" || (isPrivate && gesture_id !== undefined);
  }
}
