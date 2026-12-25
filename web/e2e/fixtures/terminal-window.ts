import type { Locator } from "@playwright/test";

/** Opens the journal of a terminal window. It lives in the menu of the window's head. */
export async function openTerminalJournal(window: Locator): Promise<void> {
  await window.getByTestId("terminal-more").click();
  // The menu renders in a portal, outside the window.
  await window.page().getByTestId("terminal-journal-toggle").click();
}
