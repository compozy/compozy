import { describe, expect, it, vi } from "vitest";

import { operatorQuit, resolveBlockedUnload, unloadPrompt, updateRestart } from "../unload-prompt";

// Invariant: a page that blocks its unload asks natively, and only Leave lets the close or reload go on.
describe("blocked unload prompt", () => {
  it("Should let the unload continue when the operator picks Leave", () => {
    const event = { preventDefault: vi.fn() };
    const ask = vi.fn(() => unloadPrompt().buttons?.indexOf("Leave") ?? -1);

    expect(resolveBlockedUnload(event, ask)).toBe(true);
    expect(ask).toHaveBeenCalledWith(unloadPrompt());
    expect(event.preventDefault).toHaveBeenCalledTimes(1);
  });

  it("Should keep the page when the operator picks Stay or dismisses the prompt", () => {
    const stay = { preventDefault: vi.fn() };
    expect(resolveBlockedUnload(stay, () => unloadPrompt().buttons?.indexOf("Stay") ?? -1)).toBe(
      false
    );
    const dismissed = { preventDefault: vi.fn() };
    expect(resolveBlockedUnload(dismissed, () => unloadPrompt().cancelId ?? -1)).toBe(false);

    expect(stay.preventDefault).not.toHaveBeenCalled();
    expect(dismissed.preventDefault).not.toHaveBeenCalled();
    expect(unloadPrompt().defaultId).toBe(unloadPrompt().cancelId);
  });
});

// Invariant: an operator Quit quits only after the page lets it, and one Quit shows one prompt.
describe("operator quit", () => {
  it("Should defer the update on Stay and release the lock only after Leave", async () => {
    const cleanup = vi.fn(async () => {});
    const release = vi.fn();
    const requestClose = vi.fn(async (_reason: "update"): Promise<boolean> => restart.ownsQuit());
    const restart = updateRestart(() => ({ requestClose }), cleanup, release);
    requestClose.mockResolvedValueOnce(false);
    expect(await restart.confirmRestart()).toBe(false);
    expect(requestClose).toHaveBeenCalledWith("update");
    expect(restart.ownsQuit()).toBe(false);
    expect(cleanup).not.toHaveBeenCalled();
    expect(release).not.toHaveBeenCalled();

    expect(await restart.confirmRestart()).toBe(true);
    await restart.prepareForRestart(new AbortController().signal);
    expect(cleanup).toHaveBeenCalledOnce();
    expect(release).toHaveBeenCalledOnce();
    expect(restart.releaseAfterError()).toBe(true);
    expect(restart.ownsQuit()).toBe(false);
  });

  it("Should keep the app open on Stay and ask again on the next Quit", async () => {
    const quit = vi.fn(async () => {});
    const answers = [false, true];
    const requestClose = vi.fn(async () => answers.shift() ?? true);
    const requestQuit = operatorQuit(() => ({ requestClose }), quit, { error: vi.fn() });

    await requestQuit();
    expect(requestClose).toHaveBeenCalledTimes(1);
    expect(quit).not.toHaveBeenCalled();

    await requestQuit();
    expect(requestClose).toHaveBeenCalledTimes(2);
    expect(quit).toHaveBeenCalledTimes(1);
  });

  it("Should join a Quit that arrives while the page is still answering", async () => {
    const answer = Promise.withResolvers<boolean>();
    const requestClose = vi.fn(() => answer.promise);
    const quit = vi.fn(async () => {});
    const requestQuit = operatorQuit(() => ({ requestClose }), quit, { error: vi.fn() });

    const first = requestQuit();
    const second = requestQuit();
    expect(second).toBe(first);
    answer.resolve(true);
    await first;

    expect(requestClose).toHaveBeenCalledTimes(1);
    expect(quit).toHaveBeenCalledTimes(1);
  });

  it("Should quit at once when no product window can ask", async () => {
    const quit = vi.fn(async () => {});
    await operatorQuit(() => null, quit, { error: vi.fn() })();

    expect(quit).toHaveBeenCalledTimes(1);
  });
});
