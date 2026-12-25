import { fireEvent, render, screen } from "@testing-library/react-native";

import { Button } from "../button";

describe("Button", () => {
  it("Should block presses and report the busy state while it loads", async () => {
    const onPress = jest.fn();
    await render(<Button label="Sign out" loading onPress={onPress} />);

    const button = screen.getByRole("button", { name: "Sign out" });
    await fireEvent.press(button);
    expect(onPress).not.toHaveBeenCalled();
    expect(button).toBeBusy();
    expect(button).toBeDisabled();
  });

  it("Should give its icon the disabled color only while it is disabled", async () => {
    const leading = jest.fn(() => null);
    await render(<Button label="Continue with Apple" leading={leading} />);
    expect(leading).toHaveBeenLastCalledWith({ color: "primary-foreground", disabled: false });

    await screen.rerender(<Button label="Continue with Apple" leading={leading} disabled />);
    expect(leading).toHaveBeenLastCalledWith({ color: "subtle", disabled: true });
  });

  it("Should block presses while it is disabled, and accept them after", async () => {
    const onPress = jest.fn();
    await render(<Button label="Unlock" disabled onPress={onPress} />);
    await fireEvent.press(screen.getByRole("button", { name: "Unlock" }));
    expect(onPress).not.toHaveBeenCalled();

    await screen.rerender(<Button label="Unlock" onPress={onPress} />);
    await fireEvent.press(screen.getByRole("button", { name: "Unlock" }));
    expect(onPress).toHaveBeenCalledTimes(1);
  });
});
