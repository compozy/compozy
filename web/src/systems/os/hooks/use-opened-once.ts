import { useState } from "react";

/**
 * True from the first time `open` is true. A host uses it to load a dialog's code on first use and
 * then keep the dialog mounted, so its exit animation and its state survive each close.
 */
export function useOpenedOnce(open: boolean): boolean {
  const [opened, setOpened] = useState(open);
  if (open && !opened) setOpened(true);
  return opened || open;
}
