import { randomUUID } from "node:crypto";
import type { ContextMenuParams, WebContents } from "electron";

import type { GuestMenuAction } from "./menu-event";

const textLimit = 8192;

interface OpenMenu {
  id: string;
  x: number;
  y: number;
  image: string;
  actions: readonly GuestMenuAction[];
}

function pageAddress(raw: string): string {
  if (!raw || raw.length > textLimit || !URL.canParse(raw)) return "";
  const { protocol, username, password } = new URL(raw);
  return /^https?:$/u.test(protocol) && !username && !password ? raw : "";
}

function hasSelection({ formControlType, selectionText }: ContextMenuParams): boolean {
  return formControlType !== "input-password" && selectionText !== "";
}

/** The limit applies only to the text. Without it, the web shell offers Copy but not Search. */
function reportedText({ selectionText }: ContextMenuParams): string {
  return Buffer.byteLength(selectionText) <= textLimit ? selectionText : "";
}

// The same order as the menu of a streamed page.
function menuTarget(params: ContextMenuParams, selected: boolean, link: string) {
  if (params.isEditable) return "field";
  if (selected) return "selection";
  if (params.mediaType === "image") return "image";
  return link ? "link" : "page";
}

/**
 * The page's own menu, which the web shell draws. Electron reports a right-click only when no frame
 * of the page canceled it. The menu ends with its page, and one action uses it.
 */
export class GuestMenu {
  readonly #guest: WebContents;
  #open: OpenMenu | undefined;

  constructor(guest: WebContents, show: (menu: Record<string, unknown>) => void) {
    this.#guest = guest;
    guest.on("did-start-navigation", () => this.cancel());
    guest.on("context-menu", (_event, params) => {
      const selected = hasSelection(params);
      const link = pageAddress(params.linkURL);
      const target = menuTarget(params, selected, link);
      const image = target === "image" ? pageAddress(params.srcURL) : "";
      const actions: GuestMenuAction[] = ["copy", "select_all", "inspect"];
      if (target === "field") actions.push("paste");
      if (target === "image" && params.hasImageContents) actions.push("copy_image");
      if (image) actions.push("save_image");
      const { x, y } = params;
      this.#open = { id: randomUUID(), x, y, image, actions };
      const around = target === "image" || target === "selection" ? link : "";
      show({
        menu_id: this.#open.id,
        x,
        y,
        target,
        actions,
        selected,
        text: target === "selection" ? reportedText(params) : "",
        url: target === "link" ? link : image,
        link_url: around,
      });
    });
  }

  cancel(): void {
    this.#open = undefined;
  }

  /** Does one action of the menu on screen. An old menu does nothing and returns false. */
  run(id: string, action: GuestMenuAction): boolean {
    const menu = this.#open;
    if (menu?.id !== id || !menu.actions.includes(action)) return false;
    this.cancel();
    const guest = this.#guest;
    switch (action) {
      case "copy":
        guest.copy();
        break;
      case "paste":
        guest.paste();
        break;
      case "select_all":
        guest.selectAll();
        break;
      case "copy_image":
        // Electron takes the point of the menu, also for a page inside another window.
        guest.copyImageAt(menu.x, menu.y);
        break;
      case "save_image":
        guest.downloadURL(menu.image);
        break;
      case "inspect":
        if (!guest.isDevToolsOpened()) guest.openDevTools({ mode: "detach" });
        guest.inspectElement(menu.x, menu.y);
        break;
    }
    return true;
  }
}
