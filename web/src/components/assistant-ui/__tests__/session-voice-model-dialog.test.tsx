// Invariant: the on-device model is offered with its real size. Before the daemon reports the
// size, the dialog names no number instead of claiming an empty download.
// Owning layer: the setup dialog component.
import { render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { VOICE_LOCAL_MODEL_FIXTURES } from "@/systems/session/mocks/voice-fixtures";

import { VoiceModelDialog } from "../session-voice-model-dialog";

function renderDialog(model?: (typeof VOICE_LOCAL_MODEL_FIXTURES)["absent"]) {
  render(<VoiceModelDialog step="offer" model={model} error="" accept={vi.fn()} close={vi.fn()} />);
}

describe("VoiceModelDialog", () => {
  it("Should not claim a 0 MB download before the daemon reports the size", () => {
    renderDialog();
    expect(screen.getByTestId("composer-voice-model-accept")).toHaveTextContent(/^Download$/);
    expect(screen.queryByText(/0 MB/)).toBeNull();
  });

  it("Should offer the download with the size the daemon reports", () => {
    renderDialog(VOICE_LOCAL_MODEL_FIXTURES.absent);
    expect(screen.getByTestId("composer-voice-model-accept")).toHaveTextContent("Download 593 MB");
  });
});
