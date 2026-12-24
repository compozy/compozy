interface Loan {
  stage: HTMLElement;
  page: HTMLElement;
  /** The last other element that had the keyboard. It can be the page of another tab. */
  previous: Element | null;
}

// The app lends the keyboard of its window to one page at a time.
let loan: Loan | undefined;

/**
 * Follows the focus during a loan. Electron can confirm the focus of the page after a prompt or the
 * operator moved it, and the element that lost the keyboard gets it back when the loan ends.
 */
function followFocus({ target }: FocusEvent): void {
  if (loan && target instanceof HTMLElement && target !== loan.page) loan.previous = target;
}

/** Whether an agent uses the keyboard of the window in the page of this stage. */
export function lendsKeyboardTo(stage: HTMLElement): boolean {
  return loan?.stage === stage;
}

/** Gives the keyboard to the page of a stage for one action of its agent. */
export function lendKeyboard(stage: HTMLElement): void {
  const page = stage.querySelector<HTMLElement>("webview");
  if (!page) return;
  loan = { stage, page, previous: document.activeElement };
  document.addEventListener("focusin", followFocus);
  page.focus();
}

/** Gives the keyboard back to the element that had it. The page can be gone. */
export function returnKeyboard(stage: HTMLElement): void {
  if (loan?.stage !== stage) return;
  const { page, previous } = loan;
  loan = undefined;
  document.removeEventListener("focusin", followFocus);
  const focused = document.activeElement;
  // The operator already selected another element.
  if (focused && focused !== document.body && focused !== page) return;
  if (previous instanceof HTMLElement && previous.isConnected && previous !== document.body) {
    previous.focus({ preventScroll: true });
    // A page of another tab confirms its focus later.
    if (previous.localName === "webview" || document.activeElement === previous) return;
  }
  // No element had the keyboard, and only an element of this document can take it from the page.
  document.body.tabIndex = -1;
  document.body.focus({ preventScroll: true });
  document.body.removeAttribute("tabindex");
}
