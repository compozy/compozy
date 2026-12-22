import { render, screen, userEvent } from "@testing-library/react-native";
import { useState } from "react";

import { SendButton } from "../send-button";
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
