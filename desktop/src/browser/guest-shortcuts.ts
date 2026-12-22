import type { IpcMainEvent, WebContents } from "electron";
import type { BrowserPress } from "./browser-keymap";

const reportTimeout = 2000;

/**
 * Holds the command of one page-first key until the page answers. The guest preload tells whether
 * the page used the key. A new press, a navigation or an agent turn cancels the command.
 */
export class GuestShortcuts {
  readonly #run: (press: BrowserPress) => void;
  #waiting: BrowserPress | undefined;
  #expiry: NodeJS.Timeout | undefined;

  constructor(guest: WebContents, run: (press: BrowserPress) => void) {
    this.#run = run;
    guest.ipc.on("browser:key-report", (event, data: unknown) => this.#report(event, data));
    guest.on("did-start-navigation", () => this.cancel());
  }

  expect(press: BrowserPress): void {
    this.cancel();
    this.#waiting = press;
    this.#expiry = setTimeout(() => this.cancel(), reportTimeout);
    this.#expiry.unref();
  }

  cancel(): void {
    clearTimeout(this.#expiry);
    this.#waiting = undefined;
  }

  #report(event: IpcMainEvent, data: unknown): void {
    const press = this.#waiting;
    if (!press || !event.senderFrame || !data || typeof data !== "object") return;
    const report = data as Record<string, unknown>;
    if (
      typeof report.used !== "boolean" ||
      report.code !== press.code ||
      report.alt !== press.alt ||
      report.control !== press.control ||
      report.meta !== press.meta ||
      report.shift !== press.shift
    )
      return;
    this.cancel();
    if (!report.used) this.#run(press);
  }
}
