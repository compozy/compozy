import { useState } from "react";

/** A toolbar toggle's live-region words for turning on and off. */
export interface ToggleAnnouncementCopy {
  liveOn: string;
  liveOff: string;
}

/** The words a toggle's change announces: its on words, its off words, or none while another shelf took over. */
function toggleAnnouncement(copy: ToggleAnnouncementCopy, on: boolean, announceOff: boolean) {
  if (on) return copy.liveOn;
  return announceOff ? copy.liveOff : "";
}

/** What a toggle's live region says: set when `on` changes, kept until the next change. */
export function useToggleAnnouncement(
  copy: ToggleAnnouncementCopy,
  on: boolean,
  announceOff: boolean | undefined
): string {
  const [prevOn, setPrevOn] = useState(on);
  const [announcement, setAnnouncement] = useState("");
  if (on !== prevOn) {
    setPrevOn(on);
    setAnnouncement(toggleAnnouncement(copy, on, announceOff !== false));
  }
  return announcement;
}
