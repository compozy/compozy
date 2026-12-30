// Suite: the view of the fleet map when the map goes away and comes back
// Invariant: a map that opens again with its camera keeps the view that the owner had, also when a
// computer fills it. Another computer still gets its own view.
import { renderHook } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { MACBOOK, ready, session, STUDIO } from "../../mocks/build";
import { plainStyle } from "../../mocks/plain-style";
import { Camera } from "../../stage/camera";
import { useMapControl } from "../use-map-control";

const SIZE = { width: 1_200, height: 800, whole: 1_200 };
const snapshot = ready(
  [MACBOOK, STUDIO],
  [MACBOOK, STUDIO].map(on =>
    session({ id: `on-${on.id}`, title: on.name, activity: "Reads the code", age: 1, on })
  )
);

const openMap = (camera: Camera, focusedComputerId: string) =>
  renderHook(() =>
    useMapControl({
      snapshot,
      style: plainStyle,
      size: SIZE,
      camera,
      focusedComputerId,
      selectedSessionId: null,
      onOpenSession: () => {},
    })
  );

describe("map control", () => {
  it("Should keep the view of the owner when the map opens again on the same computer", () => {
    const camera = new Camera();
    const map = openMap(camera, STUDIO.id);
    const { page } = map.result.current.visits;
    camera.pan(-60, -40);
    const { pose } = camera;
    // A room takes the map away and gives it back.
    map.unmount();

    const again = openMap(camera, STUDIO.id);
    expect(camera.aim()).toEqual(pose);
    expect(again.result.current.visits.page).toBe(page);
    again.unmount();

    openMap(camera, MACBOOK.id);
    expect(camera.aim()).not.toEqual(pose);
  });

  it("Should show a computer in full when the map goes away during the flight", () => {
    const camera = new Camera();
    const map = openMap(camera, STUDIO.id);
    const goal = camera.aim();
    map.unmount();
    expect(camera.pose).toEqual(goal);
  });
});
