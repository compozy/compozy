// Suite: the label above the place of one computer
// Invariant: in every width of the view the label says the state, the last contact, what helps and
// the counts. The name gives its room first. A computer without a known machine keeps an icon.
// Owning layer: the label plan, from the insets of the camera to the drawn label.
import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { ComputerPlatformIcon } from "@/systems/computers/components/computer-platform-icon";

import { asking, fleet, STUDIO } from "../../chrome/__tests__/fleet-fixtures";
import type { FleetComputer, FleetSession, FleetSessionState } from "../../contract";
import { planWorld } from "../../layout/world";
import { stateCounts } from "../../lib/selectors";
import { insetFor } from "../../map-insets";
import { plainStyle } from "../../mocks/plain-style";
import { buildScene } from "../build-scene";
import { Camera } from "../camera";
import { inside } from "../geometry";
import { planLabels } from "../labels";
import { PlaceLabel } from "../place-label";
import { nextDetail } from "../readout";

const PHONE = { width: 320, height: 560 };
const DESKTOP = { width: 1_200, height: 800 };
const NAME = "engineering-build-computer-of-the-second-office";
const LAST_SEEN = "2 hours ago";

const inState = (state: FleetSessionState, id: string = state): FleetSession =>
  asking(id, { computerId: STUDIO.id, state, question: undefined, interaction: undefined });

/** Shows the label as the map does after it fits this computer into a view of `size`. */
function showLabel(
  overrides: Partial<FleetComputer>,
  sessions: readonly FleetSession[],
  size: { width: number; height: number }
) {
  const computer = { ...STUDIO, ...overrides };
  const snapshot = fleet([computer], sessions);
  const world = planWorld(snapshot, plainStyle.metrics, size.width / size.height);
  const scene = buildScene(world, snapshot, plainStyle, "en");
  const place = scene.places[0]!;
  const camera = new Camera();
  camera.setViewport(size.width, size.height);
  camera.setWorld(world.width, world.height);
  const phone = size.width < 640;
  insetFor({ camera, scene, snapshot, phone }, place.bounds);
  camera.fit(place.bounds, { jump: true });
  const { x, y, zoom } = camera.pose;
  const view = { x: -x, y: -y, ...size };
  const detail = nextDetail(null, zoom);
  const { places } = planLabels({
    scene,
    snapshot,
    links: scene.links,
    locale: "en",
    zoom,
    detail,
    width: size.width,
    rest: { zoom, view, controls: [] },
    window: null,
    markers: [],
    selectedId: null,
  });
  const spot = places.get(computer.id);
  if (!spot) throw new Error("The place has no label");
  render(
    <PlaceLabel
      computer={computer}
      counts={stateCounts(snapshot, computer.id)}
      detail={detail}
      floor={place.floor}
      onAction={() => {}}
      onOpen={() => {}}
      spot={spot}
    />
  );
  return { spot, isWhole: inside(spot.rect, view) };
}

describe("place label", () => {
  beforeEach(() => {
    // Without a canvas each letter is as wide as the font is high, so the label has little room.
    vi.spyOn(HTMLCanvasElement.prototype, "getContext").mockReturnValue(null);
  });

  afterEach(() => {
    vi.restoreAllMocks();
  });

  it.each<[string, Partial<FleetComputer>, readonly string[], string]>([
    ["is offline", { link: "offline", lastSeen: LAST_SEEN }, ["Offline", LAST_SEEN], "Reconnect"],
    [
      "needs attention",
      { link: "failed", lastSeen: LAST_SEEN },
      ["Needs attention", LAST_SEEN],
      "Retry",
    ],
    ["did not give its sessions", { catalogFailed: true }, ["Sessions did not load"], "Retry"],
  ])(
    "Should keep the state and the action of a computer with a long name that %s at 320 px",
    (_case, computer, words, action) => {
      const { isWhole } = showLabel({ ...computer, name: NAME }, [inState("asleep")], PHONE);
      for (const word of words) {
        expect(screen.getByText(word, { exact: false })).toBeInTheDocument();
      }
      expect(screen.getByRole("button", { name: `${action}: ${NAME}` })).toBeInTheDocument();
      expect(isWhole).toBe(true);
    }
  );

  it("Should keep every count of a computer with a long name at 320 px", () => {
    const states: readonly FleetSessionState[] = ["needs_you", "working", "failed", "waiting"];
    const sessions = [...states, "done" as const].map(state => inState(state));
    const { isWhole } = showLabel({ name: NAME, moreFinished: 40 }, sessions, PHONE);
    for (const count of ["Needs you: 1", "Working: 1", "Failed: 1", "Waiting: 1", "Finished: 1"]) {
      expect(screen.getByText(count)).toBeInTheDocument();
    }
    expect(screen.getByText("40 more finished sessions in the list")).toBeInTheDocument();
    expect(isWhole).toBe(true);
  });

  it("Should make the name shorter before the count leaves its line", () => {
    const sessions = [inState("working")];
    const wide = showLabel({ name: NAME }, sessions, DESKTOP);
    cleanup();
    const narrow = showLabel({ name: NAME }, sessions, PHONE);
    expect(screen.getByText("Working: 1")).toBeInTheDocument();
    expect(narrow.spot.name).toBeLessThan(wide.spot.name);
    expect(narrow.spot.rect.height).toBe(wide.spot.rect.height);
    expect(narrow.isWhole).toBe(true);
  });

  it.each<Pick<FleetComputer, "platform" | "iconKind">>([
    { platform: "linux_x86_64", iconKind: "linux" },
    { platform: "darwin_arm64", iconKind: "laptop" },
    { platform: "windows_x86_64", iconKind: "windows" },
  ])("Should show the icon of the lists for an older computer on $platform", known => {
    showLabel({ ...known, device: undefined }, [inState("working")], DESKTOP);
    const onMap = document.querySelector('[data-slot="computer-icon"]');
    const { container } = render(<ComputerPlatformIcon {...known} />);
    expect(onMap?.innerHTML).toBeTruthy();
    expect(onMap?.innerHTML).toBe(container.querySelector("svg")?.innerHTML);
  });
});
