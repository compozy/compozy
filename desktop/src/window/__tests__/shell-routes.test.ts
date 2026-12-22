import { EventEmitter } from "node:events";
import type { IpcRenderer, WebContents } from "electron";
import { expect, it, vi } from "vitest";

import { createProductRoutes, PRODUCT_ROUTE_CHANNEL } from "../../product/product-routes";
import { ShellRoutes } from "../shell-routes";

// Invariant: a path goes to the shell page only while that page can open it. In every other case
// the caller gets `false` and loads the URL, so no path is lost.
function shell() {
  const contents = Object.assign(new EventEmitter(), { ipc: new EventEmitter(), send: vi.fn() });
  const ipc = Object.assign(new EventEmitter(), {
    send: (channel: string, ...values: unknown[]) => contents.ipc.emit(channel, "shell", ...values),
  });
  contents.send.mockImplementation((channel: string, path: string) => ipc.emit(channel, {}, path));
  const routes = new ShellRoutes(
    contents as unknown as WebContents,
    event => (event as unknown) === "shell"
  );
  return { contents, routes, bridge: createProductRoutes(ipc as unknown as IpcRenderer) };
}
const target = "http://localhost:4190/sessions?view=board";

it("opens a path in the page only while the page listens", () => {
  const { contents, routes, bridge } = shell();
  expect(routes.open(target)).toBe(false);

  const opened = vi.fn();
  const stop = bridge.onOpen(opened);
  expect(routes.open(target)).toBe(true);
  expect(opened).toHaveBeenCalledExactlyOnceWith("/sessions?view=board");

  stop();
  expect(routes.open(target)).toBe(false);
  expect(contents.send).toHaveBeenCalledExactlyOnceWith(
    PRODUCT_ROUTE_CHANNEL,
    "/sessions?view=board"
  );
});

it("does not send a path to a page that a load replaces", () => {
  const { contents, routes, bridge } = shell();
  bridge.onOpen(vi.fn());
  contents.emit("did-start-navigation", { isMainFrame: true, isSameDocument: true });
  contents.emit("did-start-navigation", { isMainFrame: false, isSameDocument: false });
  expect(routes.open(target)).toBe(true);

  contents.emit("did-start-navigation", { isMainFrame: true, isSameDocument: false });
  expect(routes.open(target)).toBe(false);
  // The operator chose Stay, so the page is still there.
  contents.emit("did-stop-loading");
  expect(routes.open(target)).toBe(true);

  contents.emit("did-start-navigation", { isMainFrame: true, isSameDocument: false });
  contents.emit("did-navigate");
  contents.emit("did-finish-load");
  expect(routes.open(target)).toBe(false);
});
