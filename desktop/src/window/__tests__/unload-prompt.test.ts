import { describe, expect, it, vi } from "vitest";

import { resolveBlockedUnload, UNLOAD_PROMPT } from "../unload-prompt";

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
