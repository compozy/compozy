import { describe, expect, it, vi } from "vitest";

import { operatorQuit, resolveBlockedUnload, UNLOAD_PROMPT } from "../unload-prompt";

// Invariant: a page that blocks its unload asks natively, and only Leave lets the close or reload go on.
describe("blocked unload prompt", () => {
  it("Should let the unload continue when the operator picks Leave", () => {
    const event = { preventDefault: vi.fn() };
    const ask = vi.fn(() => UNLOAD_PROMPT.buttons?.indexOf("Leave") ?? -1);

    expect(resolveBlockedUnload(event, ask)).toBe(true);
    expect(ask).toHaveBeenCalledWith(UNLOAD_PROMPT);
    expect(event.preventDefault).toHaveBeenCalledTimes(1);
  });

  it("Should keep the page when the operator picks Stay or dismisses the prompt", () => {
    const stay = { preventDefault: vi.fn() };
    expect(resolveBlockedUnload(stay, () => UNLOAD_PROMPT.buttons?.indexOf("Stay") ?? -1)).toBe(
      false
    );
    const dismissed = { preventDefault: vi.fn() };
    expect(resolveBlockedUnload(dismissed, () => UNLOAD_PROMPT.cancelId ?? -1)).toBe(false);

    expect(stay.preventDefault).not.toHaveBeenCalled();
    expect(dismissed.preventDefault).not.toHaveBeenCalled();
    expect(UNLOAD_PROMPT.defaultId).toBe(UNLOAD_PROMPT.cancelId);
  });
});

// Invariant: an operator Quit quits only after the page lets it, and one Quit shows one prompt.
describe("operator quit", () => {
  it("Should keep the app open on Stay and ask again on the next Quit", async () => {
    const quit = vi.fn(async () => {});
    const answers = [false, true];
    const requestClose = vi.fn(async () => answers.shift() ?? true);
    const requestQuit = operatorQuit(() => ({ requestClose }), quit, { error: vi.fn() });

    requestQuit();
    // A macrotask lets the whole Stay answer settle, including its pending-request reset.
    await new Promise(resolve => setTimeout(resolve, 0));
    expect(requestClose).toHaveBeenCalledTimes(1);
    expect(quit).not.toHaveBeenCalled();

    requestQuit();
    await vi.waitFor(() => expect(quit).toHaveBeenCalledTimes(1));
    expect(requestClose).toHaveBeenCalledTimes(2);
  });

  it("Should ignore a Quit that arrives while the page is still answering", async () => {
    let answer: (leave: boolean) => void = () => {};
    const requestClose = vi.fn(() => new Promise<boolean>(resolve => (answer = resolve)));
    const quit = vi.fn(async () => {});
    const requestQuit = operatorQuit(() => ({ requestClose }), quit, { error: vi.fn() });

    requestQuit();
    requestQuit();
    answer(true);

    await vi.waitFor(() => expect(quit).toHaveBeenCalledTimes(1));
    expect(requestClose).toHaveBeenCalledTimes(1);
  });

  it("Should quit at once when no product window can ask", async () => {
    const quit = vi.fn(async () => {});
    operatorQuit(() => null, quit, { error: vi.fn() })();

    await vi.waitFor(() => expect(quit).toHaveBeenCalledTimes(1));
  });
});
