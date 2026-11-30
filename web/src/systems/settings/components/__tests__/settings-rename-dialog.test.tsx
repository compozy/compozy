// Suite: Shared Settings rename dialog (account devices, computers)
// Invariant: The dialog submits the trimmed name only when it is non-empty, within the Cloud
//            limit measured in UTF-8 bytes, and different from the current name; validation and
//            server errors render inline under the field, an edit tells the owner to clear a
//            stale server error, and the dialog cannot be dismissed while a save is pending.
// Boundary IN: SettingsRenameDialog.
// Boundary OUT: Rename mutations and their callers (covered by owning hook and route suites).

import { fireEvent, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";

import { SettingsRenameDialog, type SettingsRenameDialogProps } from "../settings-rename-dialog";

function renderDialog(overrides: Partial<SettingsRenameDialogProps> = {}) {
  const props: SettingsRenameDialogProps = {
    open: true,
    eyebrow: "Devices",
    title: "Rename MacBook Pro",
    description: "Change the name shown for this device across your account.",
    label: "Device name",
    initialName: "MacBook Pro",
    testId: "rename-device",
    onOpenChange: vi.fn(),
    onSubmit: vi.fn(),
    ...overrides,
  };
  render(<SettingsRenameDialog {...props} />);
  return props;
}

describe("SettingsRenameDialog", () => {
  it("submits the trimmed name and keeps Save disabled for an unchanged name", async () => {
    const user = userEvent.setup();
    const props = renderDialog();

    const input = screen.getByLabelText("Device name");
    const save = screen.getByRole("button", { name: "Save" });
    expect(input).toHaveValue("MacBook Pro");
    expect(save).toBeDisabled();

    await user.clear(input);
    await user.type(input, "  Work laptop  ");
    expect(save).toBeEnabled();
    await user.click(save);

    expect(props.onSubmit).toHaveBeenCalledExactlyOnceWith("Work laptop");
  });

  it("submits on Enter from the field", async () => {
    const user = userEvent.setup();
    const props = renderDialog();

    const input = screen.getByLabelText("Device name");
    await user.clear(input);
    await user.type(input, "Studio{Enter}");

    expect(props.onSubmit).toHaveBeenCalledExactlyOnceWith("Studio");
  });

  it("shows inline validation for an empty name and for a name past the limit", async () => {
    const user = userEvent.setup();
    const props = renderDialog({ maxBytes: 5 });

    const input = screen.getByLabelText("Device name");
    await user.clear(input);
    expect(screen.getByTestId("rename-device-error")).toHaveTextContent("Enter a name.");
    expect(screen.getByRole("button", { name: "Save" })).toBeDisabled();

    await user.type(input, "Too long");
    expect(screen.getByTestId("rename-device-error")).toHaveTextContent(
      "Use a shorter name. Names can be up to 5 bytes"
    );
    await user.type(input, "{Enter}");
    expect(props.onSubmit).not.toHaveBeenCalled();
  });

  it("measures the limit in UTF-8 bytes like CompozyOS Cloud", () => {
    const props = renderDialog();
    const input = screen.getByLabelText("Device name");
    const save = screen.getByRole("button", { name: "Save" });

    fireEvent.change(input, { target: { value: "a".repeat(128) } });
    expect(save).toBeEnabled();
    fireEvent.change(input, { target: { value: "é".repeat(64) } });
    expect(save).toBeEnabled();
    fireEvent.change(input, { target: { value: "é".repeat(65) } });
    expect(save).toBeDisabled();
    expect(screen.getByTestId("rename-device-error")).toHaveTextContent(
      "Names can be up to 128 bytes"
    );
    expect(props.onSubmit).not.toHaveBeenCalled();
  });

  it("renders the server error inline and tells the owner to clear it on edit", async () => {
    const user = userEvent.setup();
    const props = renderDialog({
      onNameChange: vi.fn(),
      requestError: "Only a device trusted for admin can rename other devices.",
    });

    expect(screen.getByTestId("rename-device-error")).toHaveTextContent(
      "Only a device trusted for admin can rename other devices."
    );
    await user.type(screen.getByLabelText("Device name"), "x");
    expect(props.onNameChange).toHaveBeenCalled();
  });

  it("closes through Cancel", async () => {
    const user = userEvent.setup();
    const idle = renderDialog();

    await user.click(screen.getByRole("button", { name: "Cancel" }));
    expect(idle.onOpenChange).toHaveBeenCalledWith(false);
  });

  it("disables the field and blocks dismissal while pending", async () => {
    const user = userEvent.setup();
    const props = renderDialog({ pending: true });

    expect(screen.getByLabelText("Device name")).toBeDisabled();
    await user.keyboard("{Escape}");
    expect(props.onOpenChange).not.toHaveBeenCalled();
  });

  it("renders nothing while closed", () => {
    renderDialog({ open: false });

    expect(screen.queryByLabelText("Device name")).not.toBeInTheDocument();
  });
});
