import type { IpcMainInvokeEvent, WebContents } from "electron";

/** True only for a message from the top document of `page`, not from a subframe or another page. */
export function isMainFrameOf(
  event: Pick<IpcMainInvokeEvent, "sender" | "senderFrame">,
  page: WebContents
): boolean {
  const frame = event.senderFrame;
  return !!frame && event.sender === page && frame === page.mainFrame;
}
