import { randomUUID } from "node:crypto";
import {
  closeSync,
  fstatSync,
  lstatSync,
  mkdirSync,
  mkdtempSync,
  openSync,
  rmSync,
  unlinkSync,
} from "node:fs";
import { copyFile } from "node:fs/promises";
import { basename, extname, join, win32 } from "node:path";
import { app, shell, type DownloadItem, type WebContents } from "electron";

import { downloadRetry } from "./download-retry";
import { quarantine } from "./quarantine";

// Only the product window that received the opaque ID can reveal a completed file.
const completed = new WeakMap<WebContents, Map<string, string>>();

const completedLimit = 128;

interface RunningDownload {
  cancel: () => void;
  abandon: () => void;
}

const running = new WeakMap<WebContents, Map<string, RunningDownload>>();

let report: (error: unknown) => void = () => undefined;

/** Gets each failure that the list of downloads cannot explain. */
export function onDownloadError(handler: (error: unknown) => void) {
  report = handler;
}

function runningStore(product: WebContents) {
  const known = running.get(product);
  if (known) return known;
  const store = new Map<string, RunningDownload>();
  running.set(product, store);
  product.once("destroyed", () => {
    for (const download of store.values()) download.abandon();
  });
  return store;
}

/** Stops a download at the request of the operator. */
export function cancelBrowserDownload(product: WebContents, id: string) {
  const download = running.get(product)?.get(id);
  if (!download) throw new Error("This download is unavailable.");
  download.cancel();
}

async function markFile(path: string) {
  try {
    await quarantine(path);
  } catch (error) {
    report(error);
    throw error;
  }
}

interface KeptFile {
  path: string;
  name: string;
  saved: (path: string) => void;
}

/** Files that wait for the operator, in a private folder that goes away with the window. */
const keptFiles = new WeakMap<WebContents, { folder: string; files: Map<string, KeptFile> }>();

function remove(path: string) {
  try {
    rmSync(path, { recursive: true, force: true });
  } catch {
    // The system removes its temporary folder later.
  }
}

function keptStore(product: WebContents) {
  let store = keptFiles.get(product);
  if (!store) {
    const folder = mkdtempSync(join(app.getPath("temp"), "compozy-downloads-"));
    store = { folder, files: new Map() };
    keptFiles.set(product, store);
    product.once("destroyed", () => remove(folder));
  }
  return store;
}

/** Moves a file that waits into the Downloads folder. */
export async function saveKeptDownload(product: WebContents, id: string) {
  const files = keptFiles.get(product)?.files;
  const kept = files?.get(id);
  if (!files || !kept) throw new Error("This download is unavailable.");
  // A second request must not save the file again.
  files.delete(id);
  let target: ReturnType<typeof reserveDownload> | undefined;
  try {
    target = reserveDownload(kept.name);
    await copyFile(kept.path, target.path);
    await markFile(target.path);
  } catch (error) {
    files.set(id, kept);
    if (target) remove(target.path);
    throw error;
  }
  remove(kept.path);
  kept.saved(target.path);
}

function rememberFile(product: WebContents, id: string, path: string) {
  const files = completed.get(product) ?? new Map<string, string>();
  if (files.size >= completedLimit) files.delete(files.keys().next().value!);
  files.set(id, path);
  completed.set(product, files);
}

export function showBrowserDownload(product: WebContents, id: string) {
  const path = completed.get(product)?.get(id);
  if (!path) throw new Error("This download is unavailable.");
  shell.showItemInFolder(path);
}

function downloadName(raw: string) {
  const name = win32
    .basename(raw)
    .replace(/[\p{Cc}\p{Cf}<>:"|?*]/gu, "_")
    .replace(/^[. ]+|[. ]+$/gu, "");
  if (!name || /^(con|prn|aux|nul|com[1-9]|lpt[1-9])(\.|$)/iu.test(name)) return "download";
  if (Buffer.byteLength(name) <= 200) return name;
  const extension = extname(name);
  return "download" + (Buffer.byteLength(extension) <= 32 ? extension : "");
}

function reserveDownload(name: string) {
  const folder = app.getPath("downloads");
  mkdirSync(folder, { recursive: true });
  const extension = extname(name);
  const stem = basename(name, extension);
  // Reserve the name before Electron starts writing. Concurrent downloads can have the same name.
  const attempts = 20;
  for (let i = 0; i <= attempts; i++) {
    const suffix = i === attempts ? randomUUID() : String(i);
    const path = join(folder, i === 0 ? name : `${stem} (${suffix})${extension}`);
    let fd: number;
    try {
      fd = openSync(path, "wx", 0o600);
    } catch (error) {
      if ((error as NodeJS.ErrnoException).code === "EEXIST") continue;
      throw error;
    }
    try {
      const reservation = fstatSync(fd);
      return {
        path,
        discard() {
          const file = lstatSync(path, { throwIfNoEntry: false });
          if (file?.size === 0 && file.ino === reservation.ino && file.dev === reservation.dev)
            unlinkSync(path);
        },
      };
    } finally {
      closeSync(fd);
    }
  }
  throw new Error("Could not reserve a download name.");
}

interface DownloadTarget {
  product: WebContents;
  origin: string;
  tabId: string;
  /** The operator did not cause this file, so it waits until the operator saves it. */
  keep: boolean;
  /** The private page of a file. A file that waits goes away with it. */
  privatePage?: WebContents | undefined;
}

export function saveBrowserDownload(
  item: DownloadItem,
  { product, origin, tabId, keep, privatePage }: DownloadTarget
): boolean {
  if (product.isDestroyed() || product.mainFrame.origin !== origin) return false;
  const id = randomUUID();
  const name = downloadName(item.getFilename());
  let file: Pick<ReturnType<typeof reserveDownload>, "path" | "discard"> | undefined;
  const notify = (state: "progressing" | "kept" | "failed" | "cancelled", reason?: "expired") => {
    if (product.isDestroyed() || product.mainFrame.origin !== origin) return;
    product.send("browser:download", {
      tab_id: tabId,
      download_id: id,
      filename: file && !keep ? basename(file.path) : name,
      state,
      ...(reason && { reason }),
      received: Math.max(0, item.getReceivedBytes()),
      total: Math.max(0, item.getTotalBytes()),
    });
  };
  const fail = (state: "failed" | "cancelled" = "failed", reason?: "expired") => {
    notify(state, reason);
    try {
      file?.discard();
    } catch {
      // The Downloads folder may no longer be accessible.
    }
  };
  try {
    if (keep) {
      const path = join(keptStore(product).folder, id);
      file = { path, discard: () => remove(path) };
    } else file = reserveDownload(name);
    item.setSavePath(file.path);
  } catch {
    fail();
    return false;
  }
  const path = file.path;
  const retry = downloadRetry(item);
  let cancelled = false;
  let lastUpdate = Date.now();
  const updated = (_event: Electron.Event, state: "progressing" | "interrupted") => {
    // An interrupted download waits for a decision, and Electron emits no done until then.
    if (state === "interrupted") return retry.interrupted();
    const now = Date.now();
    if (now - lastUpdate < 250) return;
    lastUpdate = now;
    notify("progressing");
  };
  const downloads = runningStore(product);
  downloads.set(id, {
    cancel() {
      cancelled = true;
      item.cancel();
    },
    abandon: retry.abandon,
  });
  item.on("updated", updated);
  item.once("done", (_event, state) => {
    downloads.delete(id);
    retry.stop();
    item.off("updated", updated);
    if (state !== "completed") {
      if (cancelled) return fail("cancelled");
      return fail("failed", retry.expired ? "expired" : undefined);
    }
    const saved = (target: string) => {
      rememberFile(product, id, target);
      if (product.isDestroyed() || product.mainFrame.origin !== origin) return;
      const size = lstatSync(target, { throwIfNoEntry: false })?.size ?? 0;
      product.send("browser:download", {
        tab_id: tabId,
        download_id: id,
        filename: basename(target),
        state: "completed",
        received: size,
        total: size,
      });
    };
    if (!keep) {
      // The operator could open a file without its mark, so that file does not stay.
      void markFile(path)
        .then(
          () => saved(path),
          () => {
            remove(path);
            notify("failed");
          }
        )
        // The system error contains the name of the file, and the log must not have it.
        .catch(() => report(new Error("Could not list a completed download.")));
      return;
    }
    if (product.isDestroyed() || privatePage?.isDestroyed()) return remove(path);
    const { files } = keptStore(product);
    files.set(id, { path, name, saved });
    privatePage?.once("destroyed", () => {
      if (files.delete(id)) remove(path);
    });
    notify("kept");
  });
  notify("progressing");
  return true;
}
