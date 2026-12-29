// Suite: answers on the fleet map
// Invariant: an answer goes out one time, and its card shows what became of it: it closes when the
// session has an answer, stays with the reason when it failed, and gives no control when the answer
// cannot reach the computer.
import { LocaleProvider } from "@compozy/i18n/react";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";

import type { FleetComputerLink, FleetSnapshot, OnAnswer } from "../../contract";
import { computerById, needsYou } from "../../lib/selectors";
import { AnswerNotice } from "../answer-notice";
import { useAnswers } from "../hooks/use-answers";
import { QuestionCard } from "../question-card";
import { asking, fleet, MACBOOK, STUDIO } from "./fleet-fixtures";

interface CardsProps {
  snapshot: FleetSnapshot;
  onAnswer?: OnAnswer;
  onOpen?: (sessionId: string) => void;
}

const accept: OnAnswer = async () => ({ outcome: "answered" });

/** Every open question of a snapshot, joined to the answers as the map does it. */
function Cards({ snapshot, onAnswer = accept, onOpen = () => {} }: CardsProps) {
  const answers = useAnswers(snapshot, onAnswer);
  return (
    <>
      {needsYou(answers.snapshot).map(session => (
        <div aria-label={session.title} key={session.id} role="group">
          <QuestionCard
            answer={answers.stateOf(session)}
            computer={computerById(answers.snapshot, session.computerId)}
            onAnswer={choiceId => void answers.answer(session, choiceId)}
            onOpen={() => onOpen(session.id)}
            session={session}
          />
        </div>
      ))}
      <AnswerNotice news={answers.news} />
    </>
  );
}

const allow = () => screen.getByRole("button", { name: /Allow/ });

/** An answer that waits until the test gives its result. */
function heldAnswer() {
  let finish: (result: Awaited<ReturnType<OnAnswer>>) => void = () => {};
  const held = new Promise<Awaited<ReturnType<OnAnswer>>>(resolve => {
    finish = resolve;
  });
  return { onAnswer: vi.fn<OnAnswer>(() => held), finish };
}

describe("question card", () => {
  it("Should send one answer, wait for it and then close", async () => {
    const user = userEvent.setup();
    const { onAnswer, finish } = heldAnswer();
    const session = asking("ship");
    render(<Cards onAnswer={onAnswer} snapshot={fleet([MACBOOK], [session])} />);

    await user.click(allow());
    expect(screen.getByTestId("fleet-question-card")).toHaveAttribute("aria-busy", "true");
    await user.click(allow());
    await user.click(screen.getByRole("button", { name: "Not now" }));
    expect(onAnswer).toHaveBeenCalledExactlyOnceWith(session, "allow");

    finish({ outcome: "answered" });
    await waitFor(() => expect(screen.queryByRole("group", { name: "ship" })).toBeNull());
    expect(screen.getByTestId("fleet-answer-notice")).toHaveTextContent("ship");
  });

  it("Should close and say it when another place answered first", async () => {
    const user = userEvent.setup();
    const session = asking("ship");
    render(
      <Cards
        onAnswer={async () => ({ outcome: "answered_elsewhere" })}
        snapshot={fleet([MACBOOK], [session])}
      />
    );

    await user.click(allow());
    await waitFor(() => expect(screen.queryByRole("group", { name: "ship" })).toBeNull());
    expect(screen.getByTestId("fleet-answer-notice")).toHaveTextContent(/already has an answer/);
  });

  it.each<[string, OnAnswer, string]>([
    [
      "the computer refuses it",
      async () => ({ outcome: "failed", message: "The studio does not trust this computer" }),
      "The studio does not trust this computer",
    ],
    [
      "the request breaks",
      () => Promise.reject(new Error("offline")),
      "Couldn't send your answer. Try again.",
    ],
  ])(
    "Should stay open with the reason and take a new answer when %s",
    async (_name, first, reason) => {
      const user = userEvent.setup();
      const onAnswer = vi.fn<OnAnswer>(accept).mockImplementationOnce(first);
      render(<Cards onAnswer={onAnswer} snapshot={fleet([MACBOOK], [asking("ship")])} />);

      await user.click(allow());
      expect(await screen.findByRole("alert")).toHaveTextContent(reason);

      await user.click(allow());
      await waitFor(() => expect(screen.queryByRole("group", { name: "ship" })).toBeNull());
      expect(onAnswer).toHaveBeenCalledTimes(2);
    }
  );

  it("Should keep an answered question closed, and show the next question of the session", async () => {
    const user = userEvent.setup();
    const session = asking("ship");
    const { rerender } = render(<Cards snapshot={fleet([MACBOOK], [session])} />);
    await user.click(allow());
    await waitFor(() => expect(screen.queryByRole("group", { name: "ship" })).toBeNull());

    // The next read of the computer can still have the old question.
    rerender(<Cards snapshot={fleet([MACBOOK], [{ ...session }])} />);
    expect(screen.queryByRole("group", { name: "ship" })).toBeNull();

    const next = { ...session.interaction!, id: "second-question" };
    rerender(<Cards snapshot={fleet([MACBOOK], [{ ...session, interaction: next }])} />);
    expect(screen.getByRole("group", { name: "ship" })).toBeInTheDocument();
  });

  it("Should answer only the session of its own computer when two have the same ids", async () => {
    const user = userEvent.setup();
    const here = asking("ship", { title: "ship here" });
    const there = asking("ship", { title: "ship there", computerId: STUDIO.id });
    const { rerender } = render(<Cards snapshot={fleet([MACBOOK, STUDIO], [there])} />);
    await user.click(allow());
    await waitFor(() => expect(screen.queryByRole("group")).toBeNull());

    rerender(<Cards snapshot={fleet([MACBOOK, STUDIO], [here])} />);
    expect(screen.getByRole("group", { name: "ship here" })).toBeInTheDocument();
  });

  it.each([
    ["no choices", undefined],
    ["more than three choices", ["a", "b", "c", "d"].map(id => ({ id, label: `Choice ${id}` }))],
  ])("Should open the session for a question with %s", async (_name, choices) => {
    const user = userEvent.setup();
    const onOpen = vi.fn();
    const session = asking("ship", { interaction: { id: "q", kind: "question", choices } });
    render(<Cards onOpen={onOpen} snapshot={fleet([MACBOOK], [session])} />);

    const [button, ...others] = within(screen.getByRole("group")).getAllByRole("button");
    expect(others).toHaveLength(0);
    await user.click(button!);
    expect(onOpen).toHaveBeenCalledExactlyOnceWith("ship");
  });

  it("Should show the action that its approval allows", () => {
    const session = asking("ship");
    const interaction = { ...session.interaction!, action: "make deploy\ncwd: /work/api" };
    render(<Cards snapshot={fleet([MACBOOK], [{ ...session, interaction }])} />);
    expect(screen.getByText(/make deploy\s+cwd: \/work\/api/)).toBeVisible();
    expect(allow()).toBeEnabled();
  });

  it("Should name the hidden fields and offer only to open or to reject", async () => {
    const user = userEvent.setup();
    const onOpen = vi.fn();
    const onAnswer = vi.fn<OnAnswer>(accept);
    const session = asking("ship", {
      interaction: {
        id: "q",
        kind: "approval",
        choices: [{ id: "reject-once", label: "Don't allow" }],
        incomplete: { hiddenFields: ["env", "credential"] },
      },
    });
    render(<Cards onAnswer={onAnswer} onOpen={onOpen} snapshot={fleet([MACBOOK], [session])} />);

    expect(screen.getByText(/env, credential/)).toBeVisible();
    const buttons = within(screen.getByRole("group")).getAllByRole("button");
    expect(buttons.map(button => button.textContent)).toEqual(["Open session", "Don't allow"]);

    await user.click(buttons[0]!);
    expect(onOpen).toHaveBeenCalledExactlyOnceWith("ship");
    await user.click(buttons[1]!);
    expect(onAnswer).toHaveBeenCalledExactlyOnceWith(session, "reject-once");
  });

  it.each<Exclude<FleetComputerLink, "online">>([
    "connecting",
    "reconnecting",
    "offline",
    "failed",
    "incompatible",
    "needs_pro",
    "disabled",
  ])("Should give the reason and no control when the link is %s", link => {
    render(<Cards snapshot={fleet([{ ...MACBOOK, link }], [asking("ship")])} />);
    const card = screen.getByRole("group", { name: "ship" });
    expect(within(card).queryByRole("button")).toBeNull();
    expect(within(card).getByText(/\bmacbook\b/)).toBeInTheDocument();
  });

  it("Should follow the language of the app", () => {
    render(
      <LocaleProvider locale="pt-BR">
        <Cards snapshot={fleet([{ ...MACBOOK, link: "offline" }], [asking("ship")])} />
      </LocaleProvider>
    );
    expect(screen.getByText("macbook está offline. Responda quando ele voltar.")).toBeVisible();
  });
});
