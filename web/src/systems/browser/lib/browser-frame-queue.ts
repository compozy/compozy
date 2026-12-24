import type { BrowserFrameViewport } from "./browser-wire-messages";

export interface ArrivedPicture {
  jpeg: ArrayBuffer;
  /** Ends when another size or another document replaces the picture. */
  paint: AbortSignal;
  viewport?: BrowserFrameViewport;
}

/** Shows one picture at a time. A new picture replaces the one that waits, so a slow client skips. */
export class BrowserFrameQueue {
  private waiting?: ArrivedPicture;
  private busy = false;

  /** `show` handles its own errors. */
  constructor(private readonly show: (picture: ArrivedPicture) => Promise<void>) {}

  push(picture: ArrivedPicture) {
    this.waiting = picture;
    if (!this.busy) void this.run();
  }

  private async run() {
    this.busy = true;
    while (this.waiting) {
      const next = this.waiting;
      this.waiting = undefined;
      // react-doctor-disable-next-line react-doctor/async-await-in-loop -- one picture at a time is the point: a picture that arrives during the decode replaces the one that waits.
      await this.show(next);
    }
    this.busy = false;
  }
}
