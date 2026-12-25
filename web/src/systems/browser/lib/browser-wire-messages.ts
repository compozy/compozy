import { BROWSER_WIRE, type BrowserServerMessageType } from "@/generated/browser-wire";
import type { BrowserFindResult, BrowserControl, BrowserTab, BrowserViewport } from "../types";

export type FrameMeta = { revision: number; generation: number; scale: number };
export type BrowserFrameViewport = BrowserViewport & { zoom?: number };
export type BrowserPoint = { x: number; y: number };
/** Actions that the daemon does for one page menu. */
export type BrowserContextAction = "paste" | "select_all" | "copy_image" | "save_image" | "inspect";
/** What this client can do. The daemon then changes the stream for it. */
export type BrowserClientFeature = (typeof BROWSER_WIRE.display.features)[number];
export type BrowserWireInput =
  | { type: "ack" | "pause" | "resume" | "probe" | "take_control" | "release_control" }
  | {
      type: "display";
      dpr: number;
      css_width: number;
      css_height: number;
      theme?: string;
      /** Only for a daemon that offers `client_features`. */
      features?: BrowserClientFeature[];
    }
  | { type: "frame_cap"; max_fps?: number; max_width?: number; max_quality?: number }
  | ({
      type: "mouse";
      action: "mouseMoved" | "mousePressed" | "mouseReleased";
      button: string;
      buttons: number;
      clickCount: number;
      modifiers: number;
      /** The pointer left the page, so its hover ends. Only for a daemon with `pointer_left`. */
      left?: true;
    } & BrowserPoint)
  | ({ type: "wheel"; deltaX: number; deltaY: number; modifiers: number } & BrowserPoint)
  | {
      type: "key";
      action: "rawKeyDown" | "keyUp" | "keyDown";
      key: string;
      code: string;
      windowsVirtualKeyCode?: number;
      text: string;
      modifiers: number;
      /** Asks for a `key_report`. It names this press only, and not its command. */
      shortcut_id?: string;
      /** The next four are only for a daemon that offers `key_details`. */
      repeat?: boolean;
      /** The `location` of the DOM event. */
      location?: number;
      keypad?: boolean;
      /** The system of the operator. The daemon maps its editing shortcuts to the host. */
      platform?: "mac" | "windows" | "linux";
    }
  | { type: "text"; text: string }
  | { type: "on_screen"; client_id: string; on_screen: boolean; focused: boolean }
  /** What an operator can do to a page while an agent has its control. */
  | ({ type: "passive_action" } & (
      | ({ action: "wheel"; deltaX: number; deltaY: number; modifiers: number } & BrowserPoint)
      | { action: "find"; query: string; direction: "forward" | "backward" }
      | { action: "zoom"; zoom: number }
      | { action: "copy" }
    ))
  /** `menu_id` names the element. The client never sends its address. */
  | { type: "context_action"; menu_id: string; action: BrowserContextAction; text?: string }
  | { type: "resize"; width: number; height: number }
  | { type: "navigate"; url: string }
  | {
      type: "dialog";
      dialog_id: string;
      document_gen: number;
      accept: boolean;
      prompt_text?: string;
      username?: string;
      password?: string;
    }
  | ({ type: "select_menu"; selector?: string } & (
      | { index: number; value?: string }
      | { value: string; index?: number }
    ));

/** Only the client whose gesture caused an effect gets these. */
interface BrowserGestureOwner {
  client_id?: string;
  gesture_id?: string;
}
export type BrowserWireEvent =
  /** `driving` is about this viewer. An older daemon omits it. */
  | ({ type: "control"; driving?: boolean; features?: string[] } & BrowserControl)
  | {
      type: "viewport";
      viewport: BrowserViewport;
      width?: number;
      height?: number;
      revision?: number;
      scale?: number;
      zoom?: number;
    }
  | ({ type: "frame_meta" } & FrameMeta)
  /** The main document is new. An older daemon also sends this in place of `page_info`. */
  | { type: "navigation" }
  /** The title, the address, the history or the load state changed. The document is the same. */
  | { type: "page_info" }
  | { type: "annotation_ended"; annotation_session_id: string; document_seq: number }
  | { type: "cursor"; css: string }
  | {
      type: "pointer";
      x?: number;
      y?: number;
      active?: boolean;
      owner?: string;
      epoch?: number;
      action?: string;
    }
  | { type: "dialog"; dialog: BrowserTab["pending_dialog"] }
  | ({ type: "file_chooser" } & BrowserTab["pending_file_choosers"][number])
  | {
      type: "select_menu";
      options: { label: string; value?: string; disabled?: boolean; selected?: boolean }[];
      selector?: string;
      x?: number;
      y?: number;
    }
  | ({
      type: "download";
      filename: string;
      download_id?: string;
      doc_id?: string;
      size?: number;
      /**
       * A file of the page that is not ready. The daemon names it again when the file is ready, and
       * the message then has a `download_id`.
       */
      transfer_id?: string;
      state?: string;
      /** Bytes that the daemon has, while the file downloads. */
      received?: number;
      /** Why the daemon stopped the download. */
      reason?: string;
      /** This client saves the file once, because its operator started the download. */
      auto_save?: boolean;
    } & BrowserGestureOwner)
  | {
      type: "popup";
      url: string;
      tab_id?: string;
      opener_tab_id?: string;
      blocked?: boolean;
      client_id?: string;
      foreground?: boolean;
    }
  | ({ type: "clipboard"; text: string } & BrowserGestureOwner)
  /** A right-click that the page did not cancel. The point is in CSS pixels of the page. */
  | ({
      type: "context_menu";
      menu_id: string;
      target: "page" | "link" | "image" | "selection" | "field";
      url?: string;
      /** The link around an image or a selection. */
      link_url?: string;
      text?: string;
      selected?: boolean;
      actions: BrowserContextAction[];
    } & BrowserPoint)
  /** Whether the page used a key event that had a `shortcut_id`. Only its sender gets this. */
  | { type: "key_report"; shortcut_id: string; used: boolean }
  | ({ type: "find_result" } & BrowserFindResult)
  | { type: "login_request" | "host_setup" | "error"; message?: string; code?: string };

/** Removes what the daemon did not offer. Returns nothing when the message then has no meaning. */
export function offeredInput(
  input: BrowserWireInput,
  offered: ReadonlySet<string>
): BrowserWireInput | undefined {
  if (input.type === "mouse" && input.left && !offered.has("pointer_left")) return;
  if (input.type !== "key" || offered.has("key_details")) return input;
  const older = { ...input };
  delete older.repeat;
  delete older.location;
  delete older.keypad;
  delete older.platform;
  return older;
}

/** Returns nothing for a message that this client does not know. */
export function parseBrowserEvent(data: string): BrowserWireEvent | undefined {
  const event: unknown = JSON.parse(data);
  if (
    !event ||
    typeof event !== "object" ||
    !("type" in event) ||
    !BROWSER_WIRE.server.includes(event.type as BrowserServerMessageType)
  )
    return;
  return event as BrowserWireEvent;
}
