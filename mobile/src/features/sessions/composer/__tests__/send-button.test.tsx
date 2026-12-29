import { LocaleProvider } from "@compozy/i18n/react";
import { render, screen, userEvent } from "@testing-library/react-native";
import { useState } from "react";

import { SendButton } from "../send-button";
import { WorktreeNotice } from "../worktree-notice";
import { sendModeChoices } from "../send-feedback";

const CHOICES = sendModeChoices({ stopping: false, queueFull: false });

function Harness({ busy, onSend }: { busy: boolean; onSend(mode?: string): void }) {
  const [choosing, setChoosing] = useState(false);
  return (
    <SendButton
      enabled
      choices={busy ? CHOICES : []}
      choosing={choosing}
      onSend={onSend}
      onOpenChoices={() => setChoosing(true)}
      onCloseChoices={() => setChoosing(false)}
    />
  );
}

beforeEach(() => jest.useFakeTimers());
afterEach(() => jest.useRealTimers());

describe("SendButton", () => {
  it("Should keep the choices open after the long press ends, and send nothing", async () => {
    const user = userEvent.setup();
    const onSend = jest.fn();
    await render(<Harness busy onSend={onSend} />);

    await user.longPress(screen.getByRole("button", { name: "Send" }));
    const close = screen.getByRole("button", { name: "Close send options" });
    expect(onSend).not.toHaveBeenCalled();

    await user.press(close);
    expect(screen.getByRole("button", { name: "Send" })).toBeOnTheScreen();
    expect(onSend).not.toHaveBeenCalled();
  });

  it("Should leave the mode to the computer on a tap", async () => {
    const user = userEvent.setup();
    const onSend = jest.fn();
    await render(<Harness busy onSend={onSend} />);
    await user.press(screen.getByRole("button", { name: "Send" }));
    expect(onSend).toHaveBeenCalledWith();
  });
});

describe("WorktreeNotice", () => {
  it("Should keep the recovery action across languages and direct older computers to the desktop", async () => {
    const onContinue = jest.fn();
    const user = userEvent.setup();
    const view = (locale: "en" | "pt-BR", older = false) => (
      <LocaleProvider locale={locale}>
        <WorktreeNotice
          name="topic"
          onContinue={onContinue}
          failure={older ? "computer" : undefined}
        />
      </LocaleProvider>
    );
    const { rerender } = await render(view("en"));
    expect(
      screen.getByRole("button", { name: "Continue in the project folder" })
    ).toBeOnTheScreen();
    await rerender(view("pt-BR"));
    await user.press(screen.getByRole("button", { name: "Continuar na pasta do projeto" }));
    expect(onContinue).toHaveBeenCalledTimes(1);
    await rerender(view("pt-BR", true));
    expect(screen.queryByRole("button")).toBeNull();
    expect(screen.getByText(/Usar raiz do projeto/)).toBeOnTheScreen();
  });
});
