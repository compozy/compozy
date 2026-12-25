import type { BrowserWindow, Dialog, MessageBoxOptions, MessageBoxReturnValue } from "electron";
import { describe, expect, it, vi } from "vitest";

import { CrashRecoveryBudget } from "../crash-recovery-policy";
import { RecoveryPrompt } from "../recovery-prompt";

// Invariant: three renderer failures in a rolling minute recover automatically; the next one needs a person.
describe("crash recovery policy", () => {
  it("Should allow three reloads and then require a dialog", () => {
    const budget = new CrashRecoveryBudget();
    expect([0, 1, 2].map(second => budget.record(second * 1_000))).toEqual([
      "reload",
      "reload",
      "reload",
    ]);
    expect(budget.record(3_000)).toBe("dialog");
  });

  it("Should forget crashes outside the rolling minute", () => {
    const budget = new CrashRecoveryBudget();
    budget.record(0);
    budget.record(1_000);
    budget.record(2_000);
    expect(budget.record(60_000)).toBe("reload");
  });
});

// Invariant: a window without a working page offers a way to continue, and a stray key never quits
// the app or reloads the page.
describe("recovery prompt", () => {
  const window = {} as BrowserWindow;

  /** Message boxes that the test answers. Escape and an abort report the cancel button. */
  function prompt() {
    const boxes: { press: (label: string) => void; escape: () => void }[] = [];
    const second = Promise.withResolvers<void>();
    const showMessageBox = (_window: BrowserWindow, options: MessageBoxOptions) => {
      const box = Promise.withResolvers<MessageBoxReturnValue>();
      const close = (response: number) => box.resolve({ response, checkboxChecked: false });
      const escape = () => close(options.cancelId ?? 0);
      options.signal?.addEventListener("abort", escape);
      boxes.push({ press: label => close(options.buttons?.indexOf(label) ?? -1), escape });
      if (boxes.length === 2) second.resolve();
      return box.promise;
    };
    const openLogs = vi.fn(async () => {});
    const dialog = { showMessageBox } as unknown as Dialog;
    return {
      boxes,
      second: second.promise,
      openLogs,
      recovery: new RecoveryPrompt(dialog, openLogs),
    };
  }

  it("Should reopen on Escape and quit only on Quit", async () => {
    const { boxes, recovery } = prompt();
    const escaped = recovery.askReopen(window, "crash");
    boxes[0]?.escape();
    expect(await escaped).toBe("reopen");
    const quit = recovery.askReopen(window, "load");
    boxes[1]?.press("Quit CompozyOS");
    expect(await quit).toBe("quit");
  });

  it("Should ask again after it opens the logs", async () => {
    const { boxes, second, openLogs, recovery } = prompt();
    const answer = recovery.askReopen(window, "crash");
    boxes[0]?.press("Open logs");
    await second;
    expect(openLogs).toHaveBeenCalledOnce();
    boxes[1]?.press("Reopen window");
    expect(await answer).toBe("reopen");
  });

  it("Should reload an unresponsive page only on Reload", async () => {
    const { boxes, recovery } = prompt();
    const escaped = recovery.askReload(window);
    // The page still does not answer, but one question is enough.
    expect(await recovery.askReload(window)).toBe(false);
    expect(boxes).toHaveLength(1);
    boxes[0]?.escape();
    expect(await escaped).toBe(false);
    const reloaded = recovery.askReload(window);
    boxes[1]?.press("Reload");
    expect(await reloaded).toBe(true);
  });

  it("Should give no answer for a prompt that the page made obsolete", async () => {
    const { boxes, recovery } = prompt();
    const reopen = recovery.askReopen(window, "load");
    recovery.dismiss();
    expect(await reopen).toBeNull();
    // A crash replaces the question about a page that does not answer.
    const reload = recovery.askReload(window);
    const crashed = recovery.askReopen(window, "crash");
    expect(await reload).toBe(false);
    boxes[2]?.press("Reopen window");
    expect(await crashed).toBe("reopen");
  });
});
