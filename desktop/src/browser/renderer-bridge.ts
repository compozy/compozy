import type { IpcRenderer } from "electron";

const channels = ["popup", "crash", "turn", "pointer", "viewer_size", "pick", "devtools"] as const;
type BrowserEvent = (typeof channels)[number];

export function validBrowserID(value: unknown): value is string {
  return typeof value === "string" && /^[a-zA-Z0-9_-]{1,256}$/u.test(value);
}

function validAttachReply(data: unknown, tab: string): data is { src: string; partition: string } {
  if (!data || typeof data !== "object" || !("src" in data) || !("partition" in data)) return false;
  if (
    typeof data.src !== "string" ||
    typeof data.partition !== "string" ||
    !data.src.startsWith("about:blank#") ||
    data.src.length > 1024 ||
    !/^(?:persist:browser-[a-f0-9]{20}|incognito-[A-Za-z0-9_-]{16,80})$/u.test(data.partition)
  )
    return false;
  const params = new URLSearchParams(data.src.slice(12));
  return (
    params.get("tab") === tab &&
    /^[1-9]\d*$/u.test(params.get("gen") ?? "") &&
    /^[a-f0-9]{48}$/u.test(params.get("nonce") ?? "")
  );
}

function validEvent(event: BrowserEvent, data: unknown): data is Record<string, unknown> {
  if (!data || typeof data !== "object" || !("tab_id" in data) || !validBrowserID(data.tab_id))
    return false;
  const value = data as Record<string, unknown>;
  switch (event) {
    case "pick":
      return (
        validBrowserID(value.annotation_session_id) &&
        Number.isFinite(value.x) &&
        Number.isFinite(value.y)
      );
    case "popup":
      return typeof value.url === "string" && /^https?:\/\//iu.test(value.url);
    case "crash":
      return typeof value.exhausted === "boolean" && Number.isSafeInteger(value.delay);
    case "devtools":
      return typeof value.open === "boolean";
    case "turn":
      return typeof value.active === "boolean";
    case "viewer_size":
    case "pointer":
      return !!value.params && typeof value.params === "object";
  }
}

export function createBrowserBridge(ipc: Pick<IpcRenderer, "invoke" | "on" | "removeListener">) {
  return {
    async authorize(tab: string) {
      if (!validBrowserID(tab)) throw new TypeError("Invalid browser tab.");
      const result: unknown = await ipc.invoke("browser:authorize", tab);
      if (!validAttachReply(result, tab)) throw new Error("Browser authorization failed.");
      return { src: result.src, partition: result.partition };
    },
    async toggleDevTools(tab: string): Promise<void> {
      if (!validBrowserID(tab)) throw new TypeError("Invalid browser tab.");
      await ipc.invoke("browser:toggle-devtools", tab);
    },
    async pick(tab: string, annotation: string | null): Promise<void> {
      if (!validBrowserID(tab) || (annotation !== null && !validBrowserID(annotation))) {
        throw new TypeError("Invalid browser annotation.");
      }
      await ipc.invoke("browser:pick-mode", tab, annotation);
    },
    on(event: BrowserEvent, listener: (data: Record<string, unknown>) => void) {
      if (!channels.includes(event) || typeof listener !== "function")
        throw new TypeError("Invalid browser event.");
      const channel = "browser:" + event;
      const wrapped = (_event: unknown, data: unknown) => {
        if (validEvent(event, data)) listener(data);
      };
      ipc.on(channel, wrapped);
      return () => ipc.removeListener(channel, wrapped);
    },
  };
}
