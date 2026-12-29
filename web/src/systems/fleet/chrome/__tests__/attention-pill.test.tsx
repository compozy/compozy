// Suite: the "N need you" stepper of the fleet map
// Invariant: each press goes to the next session that needs the owner, on every computer, and an
// answer never makes it skip one.
import { act, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useState } from "react";
import { describe, expect, it } from "vitest";

import type { FleetSnapshot } from "../../contract";
import { useFleetScene } from "../../hooks/use-fleet-scene";
import { useMapVisits } from "../../hooks/use-map-visits";
import { Camera } from "../../stage/camera";
import { plainStyle } from "../../mocks/plain-style";
import { AttentionPill } from "../attention-pill";
import { useAnswers, type Answers } from "../hooks/use-answers";
import { asking, fleet, MACBOOK, STUDIO } from "./fleet-fixtures";

const SIZE = { width: 1_200, height: 800, whole: 1_200 };

const snapshot = fleet(
  [MACBOOK, STUDIO],
  [
    asking("third", { computerId: STUDIO.id, minute: 3 }),
    asking("second", { minute: 2 }),
    asking("works", { minute: 1, state: "working", interaction: undefined }),
    asking("first", { minute: 0 }),
  ]
);

function Stepper({ base }: { base: FleetSnapshot }) {
  const answers = useAnswers(base, async () => ({ outcome: "answered" }));
  return <Steps answers={answers} />;
}

function Steps({ answers }: { answers: Answers }) {
  const [camera] = useState(() => new Camera());
  const { scene } = useFleetScene(answers.snapshot, plainStyle, SIZE);
  const visits = useMapVisits({
    camera,
    scene,
    snapshot: answers.snapshot,
    phone: false,
    selectedId: null,
    onSelect: () => {},
  });
  const here = visits.visited ? scene.byId.get(visits.visited.seatId)?.session : undefined;
  return (
    <>
      <AttentionPill count={visits.asks} onNext={visits.goToNextAsk} position={visits.position} />
      <output>{here?.title}</output>
      <button onClick={() => here && void answers.answer(here, "allow")} type="button">
        Answer
      </button>
    </>
  );
}

const pill = () => screen.getByTestId("fleet-attention-pill");
const here = () => screen.getByRole("status").textContent;

describe("attention pill", () => {
  it("Should step through every computer in order and start again after the last", async () => {
    const user = userEvent.setup();
    render(<Stepper base={snapshot} />);
    expect(pill()).toHaveTextContent("3 need you");

    const seen: (string | null)[] = [];
    for (let press = 0; press < 4; press += 1) {
      await user.click(pill());
      seen.push(here());
    }
    expect(seen).toEqual(["first", "second", "third", "first"]);
    expect(pill()).toHaveTextContent("1 of 3");
  });

  it("Should go to the session after the answered one, and leave after the last answer", async () => {
    const user = userEvent.setup();
    render(<Stepper base={snapshot} />);
    const answer = () => act(async () => screen.getByRole("button", { name: "Answer" }).click());

    await user.click(pill());
    await answer();
    expect(pill()).toHaveTextContent("2 need you");

    await user.click(pill());
    expect(here()).toBe("second");
    await answer();
    expect(pill()).toHaveTextContent("1 needs you");

    await user.click(pill());
    expect(here()).toBe("third");
    await answer();
    expect(screen.queryByTestId("fleet-attention-pill")).toBeNull();
  });
});
