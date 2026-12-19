import { randomUUID } from "node:crypto";
import { closeSync, fstatSync, lstatSync, mkdirSync, openSync, unlinkSync } from "node:fs";
import { basename, extname, join, win32 } from "node:path";
import { app, shell, type DownloadItem, type WebContents } from "electron";

// Only the product window that received the opaque ID can reveal a completed file.
const completed = new WeakMap<WebContents, Map<string, string>>();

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

export function saveBrowserDownload(
  item: DownloadItem,
  product: WebContents,
  origin: string,
  tabId: string
): boolean {
  if (product.isDestroyed() || product.mainFrame.origin !== origin) return false;
  const id = randomUUID();
  const name = downloadName(item.getFilename());
  let file: ReturnType<typeof reserveDownload> | undefined;
  const notify = (state: "progressing" | "completed" | "failed") => {
    if (product.isDestroyed() || product.mainFrame.origin !== origin) return;
    product.send("browser:download", {
      tab_id: tabId,
      download_id: id,
      filename: file ? basename(file.path) : name,
      state,
      received: Math.max(0, item.getReceivedBytes()),
      total: Math.max(0, item.getTotalBytes()),
    });
  };
  const fail = () => {
    notify("failed");
    try {
      file?.discard();
    } catch {
      // The Downloads folder may no longer be accessible.
    }
  };
  try {
    file = reserveDownload(name);
    item.setSavePath(file.path);
  } catch {
    fail();
    return false;
  }
  const path = file.path;
  let lastUpdate = Date.now();
  const updated = (_event: Electron.Event, state: "progressing" | "interrupted") => {
    // An interrupted update needs a decision before Electron can emit done.
    if (state === "interrupted") {
      if (item.canResume()) item.resume();
      else item.cancel();
      return;
    }
    const now = Date.now();
    if (now - lastUpdate < 250) return;
    lastUpdate = now;
    notify("progressing");
  };
  item.on("updated", updated);
  item.once("done", (_event, state) => {
    item.off("updated", updated);
    if (state !== "completed") return fail();
    const files = completed.get(product) ?? new Map<string, string>();
    if (files.size >= 128) files.delete(files.keys().next().value!);
    files.set(id, path);
    completed.set(product, files);
    notify("completed");
  });
  notify("progressing");
  return true;
}
