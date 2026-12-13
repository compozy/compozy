// Invariant: the settings row lists the on-device model once it is on disk or on its way, and a
// refused removal is shown on the row with Remove still available to try again.
// Owning layer: the row view (the route container only binds the daemon read).
import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { VOICE_LOCAL_MODEL_FIXTURES } from "../../mocks/voice-fixtures";
import { SessionVoiceLocalModelRow } from "../session-voice-local-model-row";

describe("SessionVoiceLocalModelRow", () => {
  it("Should list nothing while the model is not downloaded", () => {
    const { container } = render(
      <SessionVoiceLocalModelRow
        model={VOICE_LOCAL_MODEL_FIXTURES.absent}
        onRemove={vi.fn()}
        removing={false}
      />
    );
    expect(container).toBeEmptyDOMElement();
  });

  it("Should show a refused removal and keep Remove available", () => {
    const onRemove = vi.fn();
    render(
      <SessionVoiceLocalModelRow
        model={VOICE_LOCAL_MODEL_FIXTURES.ready}
        onRemove={onRemove}
        removeError="model files are in use"
        removing={false}
      />
    );
    expect(screen.getByRole("alert")).toHaveTextContent("model files are in use");
    fireEvent.click(screen.getByTestId("settings-page-general-voice-local-model-remove"));
    expect(onRemove).toHaveBeenCalledTimes(1);
  });
});
