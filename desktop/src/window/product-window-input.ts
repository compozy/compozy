import { clipboard, Menu, type BrowserWindow, type IpcMainEvent } from "electron";

import { productContextMenu, type SpellcheckSettings } from "./context-menu";
import { PRODUCT_ZOOM_CHANNEL, zoomDirectionForInput, type ZoomDirection } from "./zoom-policy";

/** Wires the context menu, the zoom and the developer tools shortcut of the product page. */
export function wireProductInput(
  window: BrowserWindow,
  product: {
    readonly fromShell: (event: IpcMainEvent) => boolean;
    readonly adjustZoom: (direction: ZoomDirection) => void;
    readonly toggleDevTools: () => void;
    readonly spellcheckChanged: (settings: SpellcheckSettings) => void;
  }
): void {
  const contents = window.webContents;
  contents.on("context-menu", (_event, params) => {
    const template = productContextMenu(
      params,
      contents,
      url => {
        void clipboard.writeText(url);
      },
      product.spellcheckChanged,
      process.platform
    );
    if (template.length) Menu.buildFromTemplate(template).popup({ window });
  });
  contents.ipc.on(PRODUCT_ZOOM_CHANNEL, (event, direction: unknown) => {
    if (!product.fromShell(event)) return;
    if (direction === "in" || direction === "out" || direction === "reset")
      product.adjustZoom(direction);
  });
  let zoomKey = false;
  contents.on("before-input-event", (event, input) => {
    // Keep the View menu accelerators from claiming a key before the
    // preload can distinguish a terminal from the rest of the page.
    const zoom = zoomDirectionForInput(input, process.platform) !== null;
    if (zoomKey !== zoom) contents.setIgnoreMenuShortcuts(zoom);
    zoomKey = zoom;
    if (
      input.type === "keyDown" &&
      input.alt &&
      (input.control || input.meta) &&
      input.key.toLowerCase() === "i"
    ) {
      event.preventDefault();
      product.toggleDevTools();
    }
  });
}
