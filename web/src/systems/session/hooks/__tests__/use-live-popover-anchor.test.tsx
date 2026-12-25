// Suite: Live popover anchor for the session label picker (#2337).
// Invariant: When React remounts the anchor element while the popover is open, the anchor rect
//            follows the new element. While no element is connected, the rect keeps the last
//            known position and never collapses to (0, 0).
// Owning layer: hooks (systems/session/hooks)
import { act, renderHook, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";

import { useLivePopoverAnchor } from "../use-live-popover-anchor";

function mountButton(id: string, top: number, parent: HTMLElement = document.body) {
  const button = document.createElement("button");
  button.dataset.testid = id;
  button.getBoundingClientRect = () =>
    ({
      x: 300,
      y: top,
      width: 24,
      height: 24,
      top,
      right: 324,
      bottom: top + 24,
      left: 300,
    }) as DOMRect;
  parent.append(button);
  return button;
}

const byTestId = (id: string) => () => document.querySelector<HTMLElement>(`[data-testid="${id}"]`);

describe("useLivePopoverAnchor", () => {
  afterEach(() => {
    document.body.replaceChildren();
  });

  it("Should follow the anchor to its remounted element and keep the last rect while it is gone", async () => {
    const groupA = document.createElement("section");
    const groupB = document.createElement("section");
    document.body.append(groupA, groupB);
    mountButton("row-actions", 120, groupA);

    const { result } = renderHook(() => useLivePopoverAnchor(byTestId("row-actions")));
    expect(result.current.getBoundingClientRect().top).toBe(120);

    // The label change regroups the list: the row remounts in another section.
    act(() => {
      groupA.replaceChildren();
      mountButton("row-actions", 480, groupB);
    });
    await waitFor(() => expect(result.current.getBoundingClientRect().top).toBe(480));
    expect(result.current.contextElement?.isConnected).toBe(true);

    // A filter hides the row: the popover stays at the last known position.
    act(() => groupB.replaceChildren());
    await act(async () => {});
    expect(result.current.getBoundingClientRect()).toMatchObject({ top: 480, left: 300 });
  });

  it("Should move to the fallback anchor when the primary anchor leaves the DOM", async () => {
    const marks = mountButton("label-marks", 200);
    mountButton("row-actions", 210);

    const { result } = renderHook(() =>
      useLivePopoverAnchor(byTestId("label-marks"), byTestId("row-actions"))
    );
    expect(result.current.getBoundingClientRect().top).toBe(200);

    act(() => marks.remove());
    await waitFor(() => expect(result.current.getBoundingClientRect().top).toBe(210));
  });
});
