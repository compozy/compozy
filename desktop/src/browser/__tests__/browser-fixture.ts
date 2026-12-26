import { EventEmitter } from "node:events";
import { Duplex } from "node:stream";
import type { BrowserWindow, Session, WebContents } from "electron";
import { vi } from "vitest";

export const origin = "http://localhost:4190";
export const site = "https://a.invalid";
export const grant = {
  tab_id: "tab_1",
  driver_gen: 3,
  product_wc_id: 7,
  partition: "incognito-0123456789abcdef",
  attach_nonce: "a".repeat(48),
};
export const userAgent =
  "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) CompozyOS/0.9.0 Chrome/148.0.7778.97 Electron/45.6.2 Safari/537.36";
export const policy = {
  type: "nav_guard_policy",
  policy_version: 1,
  chain_timeout_ms: 1000,
  has_required_pre_navigate_hook: true,
};

type Request = {
  id?: number;
  webContentsId?: number;
  webContents?: Pick<WebContents, "session" | "getType">;
  initiatorOrigin?: string;
  url: string;
  resourceType: string;
};
type WindowRequest = { url: string; disposition?: string; postBody?: object };
type PermissionDetails = {
  isMainFrame: boolean;
  requestingUrl: string;
  embeddingOrigin?: string;
  securityOrigin?: string;
  mediaType?: string;
  mediaTypes?: string[];
};
type Check = (
  wc: WebContents | null,
  permission: string,
  origin: string,
  details: PermissionDetails
) => boolean;
type Ask = (
  wc: WebContents,
  permission: string,
  reply: (ok: boolean) => void,
  details: PermissionDetails
) => void;
type Intercept = (details: Request, reply: (decision: { cancel: boolean }) => void) => void;

export function electronFixture() {
  const partition = Object.assign(new EventEmitter(), {
    getUserAgent: vi.fn(() => userAgent),
    setUserAgent: vi.fn(),
    setDevicePermissionHandler: vi.fn<(handler: () => boolean) => void>(),
    setPermissionCheckHandler: vi.fn<(handler: Check) => void>(),
    setPermissionRequestHandler: vi.fn<(handler: Ask) => void>(),
    webRequest: {
      onBeforeRequest: vi.fn<(handler: Intercept) => void>(),
      onBeforeRedirect: vi.fn<(handler: (request: { id: number }) => void) => void>(),
      onCompleted: vi.fn<(handler: (request: { id: number }) => void) => void>(),
      onErrorOccurred: vi.fn<(handler: (request: { id: number }) => void) => void>(),
    },
    clearStorageData: vi.fn(async () => {}),
    clearCache: vi.fn(async () => {}),
    clearAuthCache: vi.fn(async () => {}),
    closeAllConnections: vi.fn(async () => {}),
  });
  const session = partition as unknown as Session;
  const handlers = new Map<string, (event: unknown, ...args: unknown[]) => unknown>();
  const product = Object.assign(new EventEmitter(), {
    id: grant.product_wc_id,
    mainFrame: { origin },
    focus: vi.fn(),
    isDestroyed: vi.fn(() => false),
    send: vi.fn(),
    getZoomFactor: vi.fn(() => 1),
    ipc: {
      handle(name: string, invoke: (event: unknown, ...args: unknown[]) => unknown) {
        handlers.set(name, invoke);
      },
    },
  });
  const window = Object.assign(new EventEmitter(), {
    webContents: product,
    isDestroyed: vi.fn(() => false),
    isVisible: vi.fn(() => true),
    isFocused: vi.fn(() => true),
  });
  const guest = Object.assign(new EventEmitter(), {
    session,
    id: 42,
    mainFrame: {
      origin: site,
      frames: [],
      framesInSubtree: [{ origin: site }],
      executeJavaScript: vi.fn(async (_code: string) => {}),
    },
    hostWebContents: product,
    ipc: new EventEmitter(),
    isFocused: vi.fn(() => true),
    getURL: vi.fn(() => site + "/home"),
    isDestroyed: vi.fn(() => false),
    isDevToolsOpened: vi.fn(() => false),
    openDevTools: vi.fn(),
    closeDevTools: vi.fn(),
    reload: vi.fn(),
    reloadIgnoringCache: vi.fn(),
    copy: vi.fn(),
    paste: vi.fn(),
    selectAll: vi.fn(),
    copyImageAt: vi.fn(),
    downloadURL: vi.fn(),
    inspectElement: vi.fn(),
    sendInputEvent: vi.fn(),
    setZoomFactor: vi.fn(),
    setAudioMuted: vi.fn(),
    loadURL: vi.fn(async (_url: string) => {}),
    stop: vi.fn(),
    navigationHistory: {
      getActiveIndex: vi.fn(() => 0),
      getEntryAtIndex: vi.fn((_index: number) => ({ url: site + "/home", title: "" })),
      removeEntryAtIndex: vi.fn((_index: number) => true),
      restore: vi.fn((_options: Electron.RestoreOptions) => Promise.withResolvers<void>().promise),
    },
    send: vi.fn(),
    setWindowOpenHandler:
      vi.fn<(handler: (request: WindowRequest) => { action: string }) => void>(),
    debugger: Object.assign(new EventEmitter(), {
      attach: vi.fn(),
      detach: vi.fn(),
      isAttached: () => true,
      sendCommand: vi
        .fn<(method: string, params: unknown, session?: string) => Promise<unknown>>()
        .mockResolvedValue({}),
    }),
    close: vi.fn(),
  });
  guest.close.mockImplementation(() => {
    guest.isDestroyed.mockReturnValue(true);
    guest.emit("destroyed");
  });
  const contents = guest as unknown as WebContents;
  const details = { isMainFrame: true, requestingUrl: site };
  return {
    partition,
    session,
    window,
    guest,
    product,
    contents,
    handlers,
    productContents: product as unknown as WebContents,
    browserWindow: window as unknown as BrowserWindow,
    check(
      permission: string,
      options: Partial<PermissionDetails> = {},
      wc: WebContents | null = contents
    ) {
      const [check] = partition.setPermissionCheckHandler.mock.calls[0]!;
      return check(wc, permission, site, { ...details, ...options });
    },
    request(permission: string, options: Partial<PermissionDetails> = {}, wc = contents) {
      const [ask] = partition.setPermissionRequestHandler.mock.calls[0]!;
      return new Promise<boolean>(resolve =>
        ask(wc, permission, resolve, { ...details, ...options })
      );
    },
    intercept(request: Request) {
      const [before] = partition.webRequest.onBeforeRequest.mock.calls[0]!;
      return new Promise<boolean>(resolve => before(request, ({ cancel }) => resolve(cancel)));
    },
    popup(url: string, request: Omit<WindowRequest, "url"> = {}) {
      const [open] = guest.setWindowOpenHandler.mock.calls[0]!;
      return open({ url, ...request });
    },
    /** The window that Electron makes after the handler allows it. */
    childWindow() {
      const wc = Object.assign(new EventEmitter(), {
        session,
        id: 43,
        isFocused: () => true,
        getURL: () => site + "/child",
        setWindowOpenHandler:
          vi.fn<(handler: (request: WindowRequest) => { action: string }) => void>(),
      });
      const child = Object.assign(new EventEmitter(), {
        webContents: wc,
        isDestroyed: () => false,
        isVisible: () => true,
        show: vi.fn(),
        destroy: vi.fn(),
      });
      guest.emit("did-create-window", child);
      return {
        child,
        contents: wc as unknown as WebContents,
        navigate: () => wc.emit("did-navigate"),
        press: () => wc.emit("before-mouse-event", {}, { type: "mouseDown" }),
        popup: (url: string, request: Omit<WindowRequest, "url"> = {}) =>
          wc.setWindowOpenHandler.mock.lastCall![0]({ url, ...request }),
      };
    },
  };
}

/** The certificate that Electron gives with an event. */
export function certificateOf(data: string, subjectName = "a.invalid") {
  const validExpiry = Date.UTC(2027, 0) / 1000;
  return { data, subjectName, issuerName: "Orchard CA", validExpiry };
}

// Writes are daemon-bound frames. Inject replies independently so a request never echoes to the relay.
export function relayPeer() {
  type Frame = Record<string, unknown>;
  const frames: Frame[] = [];
  const readers: ((frame: Frame) => void)[] = [];
  const stream = new Duplex({
    read() {},
    write(data: Buffer, _encoding, done) {
      const frame = JSON.parse(data.toString()) as Frame;
      const read = readers.shift();
      if (read) read(frame);
      else frames.push(frame);
      done();
    },
  });
  function receive(frame: Frame) {
    stream.emit("data", JSON.stringify(frame) + "\n");
  }
  function next() {
    const frame = frames.shift();
    return frame ? Promise.resolve(frame) : new Promise<Frame>(resolve => readers.push(resolve));
  }
  return { stream, frames, receive, next };
}
