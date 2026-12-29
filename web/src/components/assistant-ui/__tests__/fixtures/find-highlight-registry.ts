import { vi } from "vitest";

class HighlightStub {
  readonly ranges: Range[];
  constructor(...ranges: Range[]) {
    this.ranges = ranges;
  }
}

/** Keep the browser's actual range objects so the test can locate the marked message. */
export function installFindHighlightRegistry() {
  const highlights = new Map<string, HighlightStub>();
  vi.stubGlobal("Highlight", HighlightStub);
  vi.stubGlobal("CSS", { ...globalThis.CSS, highlights });
  return highlights;
}
