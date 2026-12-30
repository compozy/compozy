// Suite: the view of the fleet map when the map goes away and comes back
// Invariant: a map that opens again with its camera keeps the view that the owner had, also when a
// computer fills it. Another computer still gets its own view, and a room never changes the map.
import { act, render, renderHook } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { MACBOOK, ready, session, STUDIO } from "../../mocks/build";
import { plainStyle } from "../../mocks/plain-style";
import type { SizedMapProps } from "../../sized-map";
import { Camera } from "../../stage/camera";
import { TeamsMap } from "../../teams-map";
import { useMapControl } from "../use-map-control";

const drawn = vi.hoisted(() => ({ map: vi.fn<(props: SizedMapProps) => null>(() => null) }));

vi.mock("../../sized-map", () => ({ SizedMap: drawn.map }));

const SIZE = { width: 1_200, height: 800, whole: 1_200 };
const snapshot = ready(
  [MACBOOK, STUDIO],
  [MACBOOK, STUDIO].map(on =>
    session({ id: `on-${on.id}`, title: on.name, activity: "Reads the code", age: 1, on })
  )
);

const openMap = (camera: Camera, focusedComputerId: string | null) =>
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

  it("Should keep the computer of a phone when the owner went to one of its sessions", () => {
    const camera = new Camera();
    const map = openMap(camera, null);
    const { scene, goToSeat } = map.result.current;
    const last = scene.places.length - 1;
    const seat = [...scene.seatOf.values()].find(
      ({ computerId }) => computerId === scene.places[last]?.plan.computerId
    );
    expect(last).toBeGreaterThan(0);
    act(() => goToSeat(seat!));
    expect(map.result.current.visits.page).toBe(last);
    map.unmount();

    // A session is a closer look than a computer, so no computer fills the map here.
    expect(openMap(camera, null).result.current.visits.page).toBe(last);
  });

  it("Should keep the computer and the camera of the map while a room shows another one", () => {
    const team = ready(
      [MACBOOK, STUDIO],
      [
        session({ id: "lead", title: "Lead", activity: "Plans", age: 2, on: MACBOOK }),
        session({
          id: "part",
          title: "Part",
          activity: "Reads the code",
          age: 1,
          on: STUDIO,
          parent: "lead",
        }),
      ]
    );
    const camera = new Camera();
    const onFocusComputer = vi.fn();
    const shown = () => drawn.map.mock.lastCall![0];
    const mapOf = (room: { kind: "team"; sessionId: string } | null) => (
      <TeamsMap
        answers={{ snapshot: team, news: null, stateOf: () => null, answer: async () => {} }}
        camera={camera}
        focusedComputerId={MACBOOK.id}
        onFocusComputer={onFocusComputer}
        onNewSession={() => {}}
        onOpenRoom={() => {}}
        onOpenSession={() => {}}
        onRetryComputer={() => {}}
        room={room}
        selectedSessionId={null}
        size={SIZE}
        snapshot={team}
        style={plainStyle}
        visible
      />
    );
    const { rerender } = render(mapOf({ kind: "team", sessionId: "lead" }));
    expect(shown().focusedComputerId).toBe(MACBOOK.id);
    act(() => shown().onFocusComputer?.(STUDIO.id));
    expect(shown().focusedComputerId).toBe(STUDIO.id);
    expect(shown().camera).not.toBe(camera);
    expect(onFocusComputer).not.toHaveBeenCalled();

    rerender(mapOf(null));
    expect(shown().focusedComputerId).toBe(MACBOOK.id);
    expect(shown().camera).toBe(camera);
    act(() => shown().onFocusComputer?.(STUDIO.id));
    expect(onFocusComputer).toHaveBeenCalledWith(STUDIO.id);
  });
});
