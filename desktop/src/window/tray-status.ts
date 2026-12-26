import { execFile } from "node:child_process";
import { dirname, join } from "node:path";
import { promisify } from "node:util";
import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/desktop_menu";
import { app, dialog, Menu, nativeImage, Tray, type BrowserWindow } from "electron";

import { attentionText } from "../product/attention-badge";
import type { CloseBehavior } from "../product/product-contract";
import { closeToTray } from "./unload-prompt";
import type { ProductWindow } from "./product-window";

// The template supplies alpha. Other platforms need premultiplied BGR colors.
const colors = {
  idle: [0x91, 0x91, 0x91],
  working: [0x9e, 0xc7, 0x5b],
  attention: [0x4c, 0xb1, 0xf5],
} as const;
type State = keyof typeof colors;

function trayImage(folder: string, state: State) {
  const image = nativeImage.createFromPath(join(folder, state + "Template.png"));
  if (image.isEmpty()) throw new Error("The tray image is unavailable.");
  if (process.platform === "darwin") {
    image.setTemplateImage(true);
    return image;
  }
  const bitmap = image.toBitmap();
  for (let at = 0; at < bitmap.length; at += 4) {
    const alpha = bitmap[at + 3]! / 255;
    for (const [offset, channel] of colors[state].entries())
      bitmap[at + offset] = Math.round(channel * alpha);
  }
  return nativeImage.createFromBitmap(bitmap, image.getSize());
}

// A Tray object can exist on GNOME even when the desktop has no status area.
async function canRestore() {
  if (process.platform !== "linux") return true;
  try {
    const { stdout } = await promisify(execFile)(
      "/usr/bin/gdbus",
      [
        "call",
        "--session",
        "--dest",
        "org.kde.StatusNotifierWatcher",
        "--object-path",
        "/StatusNotifierWatcher",
        "--method",
        "org.freedesktop.DBus.Properties.Get",
        "org.kde.StatusNotifierWatcher",
        "IsStatusNotifierHostRegistered",
      ],
      { timeout: 1000, maxBuffer: 1024 }
    );
    return stdout.includes("<true>");
  } catch {
    return false;
  }
}

interface TrayOptions {
  icon: string;
  product: () => ProductWindow | null;
  showBoot: () => boolean;
  quit: () => Promise<void>;
  error: (error: unknown) => void;
  signal: AbortSignal;
}

export class TrayStatus {
  readonly #options: TrayOptions;
  readonly #folder: string;
  #tray: Tray | undefined;
  #count = 0;
  #working = false;
  #behavior: CloseBehavior = "quit";
  #closing: BrowserWindow | undefined;
  constructor(options: TrayOptions) {
    this.#options = options;
    this.#folder = join(dirname(options.icon), "tray");
    try {
      this.#tray = new Tray(trayImage(this.#folder, "idle"));
      if (process.platform !== "darwin") this.#tray.on("click", this.#open);
      app.on("activate", this.#open);
      this.refresh();
      options.signal.addEventListener(
        "abort",
        () => {
          app.off("activate", this.#open);
          this.#tray?.destroy();
          this.#tray = undefined;
        },
        { once: true }
      );
    } catch (error) {
      this.#tray?.destroy();
      this.#tray = undefined;
      options.error(error);
    }
  }

  readonly #open = () => {
    const product = this.#options.product();
    if (product?.isLoaded() || product?.isFailed()) product.focus();
    else if (!this.#options.showBoot()) product?.focus();
  };
  readonly update = (count: number, working: boolean, behavior: CloseBehavior) => {
    this.#behavior = behavior;
    if (count === this.#count && working === this.#working) return;
    this.#count = count;
    this.#working = working;
    this.refresh();
  };

  refresh() {
    const tray = this.#tray;
    if (!tray || tray.isDestroyed()) return;
    const locale = getLocale();
    const state = this.#count > 0 ? "attention" : this.#working ? "working" : "idle";
    const status =
      this.#count > 0
        ? attentionText(this.#count)
        : this.#working
          ? m.desktop_menu_tray_working({}, { locale })
          : m.desktop_menu_tray_idle({}, { locale });
    try {
      tray.setImage(trayImage(this.#folder, state));
      tray.setToolTip(app.name + " · " + status);
      tray.setContextMenu(
        Menu.buildFromTemplate([
          { label: m.desktop_menu_tray_open({ app: app.name }, { locale }), click: this.#open },
          {
            label: status,
            enabled: this.#count > 0,
            click: () => {
              this.#open();
              this.#options.product()?.send("shell:summon", { command_id: "attention.open" });
            },
          },
          { type: "separator" },
          {
            label: m.desktop_menu_quit({ app: app.name }, { locale }),
            click: () => void this.#options.quit(),
          },
        ])
      );
    } catch (error) {
      this.#options.error(error);
    }
  }

  /** Only a native window close uses the preference. Explicit quits still ask about unsaved edits. */
  readonly onClose = async (window: BrowserWindow, event: Electron.Event) => {
    if (this.#behavior === "quit" || !this.#tray || this.#tray.isDestroyed()) return;
    event.preventDefault();
    if (this.#closing === window) return;
    this.#closing = window;
    try {
      await this.#decide(window);
    } catch (error) {
      this.#options.error(error);
    } finally {
      if (this.#closing === window) this.#closing = undefined;
    }
  };

  #current(window: BrowserWindow) {
    return (
      !window.isDestroyed() &&
      this.#options.product()?.current()?.window === window &&
      !this.#options.signal.aborted
    );
  }

  async #decide(window: BrowserWindow) {
    const available = await canRestore();
    if (!this.#current(window)) return;
    return closeToTray(
      this.#behavior,
      available && !!this.#tray && !this.#tray.isDestroyed(),
      window,
      app.name,
      async options => {
        const { response } = await dialog.showMessageBox(window, options);
        // Runtime recovery can replace the window while the operator answers.
        return this.#current(window) ? response : undefined;
      },
      this.#options.quit
    );
  }
}
