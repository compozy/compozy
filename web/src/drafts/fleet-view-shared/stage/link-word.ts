import type { Detail, FleetMessage } from "../contract";
import type { PlaceLink } from "../layout/links";

const WORD: Readonly<Record<FleetMessage["kind"], string>> = {
  started: "started",
  message: "sent a message",
  file: "sent a file",
  answer: "answered",
};

/** Far away only the number of messages stays. One message needs no text there. */
export function wordOf(link: PlaceLink, detail: Detail): string {
  if (detail === "far") return link.count > 1 ? String(link.count) : "";
  return link.count > 1 ? `${link.count} messages` : WORD[link.kind];
}
