// Suite: the identity edited in place on the profile header
// Invariant: Enter or leaving saves the words, Esc puts them back, and an invalid value never saves.
// The chooser saves on close, only another look, and never changes the part that nobody touched.
// Boundary IN: `AgentInlineText`, `AgentAvatarEditor`. Boundary OUT: the update mutation, owned by
// `use-agents`.
import { fireEvent, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ComponentProps } from "react";
import { beforeAll, describe, expect, it, vi } from "vitest";

import { UIProvider } from "@compozy/ui";

import { AgentAvatarEditor, AgentInlineText } from "../agent-profile/agent-identity-editor";

function renderName(readOnly = false) {
  const onSave = vi.fn();
  render(
    <AgentInlineText
      label="Name"
      max={10}
      onSave={onSave}
      readOnly={readOnly}
      required
      textClassName=""
      value="Triage"
    />
  );
  return onSave;
}

describe("AgentInlineText", () => {
  it("Should save on Enter", async () => {
    const onSave = renderName();
    await userEvent.click(screen.getByRole("button", { name: "Edit name: Triage" }));
    await userEvent.clear(screen.getByRole("textbox", { name: "Name" }));
    await userEvent.type(screen.getByRole("textbox", { name: "Name" }), "Lead{Enter}");
    expect(onSave).toHaveBeenCalledWith("Lead");
  });

  it("Should put the words back on Escape", async () => {
    const onSave = renderName();
    await userEvent.click(screen.getByRole("button", { name: "Edit name: Triage" }));
    await userEvent.type(screen.getByRole("textbox", { name: "Name" }), "x{Escape}");
    expect(onSave).not.toHaveBeenCalled();
    expect(screen.getByRole("button", { name: "Edit name: Triage" })).toBeVisible();
  });

  it("Should stay in edit mode while an input method uses Enter and Escape", async () => {
    const onSave = renderName();
    await userEvent.click(screen.getByRole("button", { name: "Edit name: Triage" }));
    const name = screen.getByRole("textbox", { name: "Name" });
    fireEvent.change(name, { target: { value: "報告" } });
    fireEvent.keyDown(name, { key: "Enter", keyCode: 229 });
    fireEvent.keyDown(name, { key: "Escape", isComposing: true });
    expect(onSave).not.toHaveBeenCalled();
    expect(name).toHaveValue("報告");
    fireEvent.keyDown(name, { key: "Enter" });
    expect(onSave).toHaveBeenCalledWith("報告");
  });

  it("Should hold a value that's too long and say why", async () => {
    const onSave = renderName();
    await userEvent.click(screen.getByRole("button", { name: "Edit name: Triage" }));
    await userEvent.type(screen.getByRole("textbox", { name: "Name" }), " is too long{Enter}");
    expect(onSave).not.toHaveBeenCalled();
    expect(screen.getByText("Name can have up to 10 characters.")).toBeVisible();
  });

  it("Should refuse to edit an extension's agent", () => {
    renderName(true);
    expect(screen.queryByRole("button")).not.toBeInTheDocument();
    expect(screen.getByText("Triage")).toBeVisible();
  });
});

type EditorProps = ComponentProps<typeof AgentAvatarEditor>;

const BOLT_ON_SAUCER = {
  avatar: "character",
  character: "robots/bolt",
  body: { id: "rides/saucer" },
} as const satisfies EditorProps["appearance"];

async function openChooser(props: Partial<EditorProps> & Pick<EditorProps, "appearance">) {
  const onSave = vi.fn();
  render(
    <UIProvider reducedMotion="never" skipAnimations>
      <AgentAvatarEditor
        label="Triage"
        name="triage"
        onSave={onSave}
        provider={null}
        readOnly={false}
        size={80}
        state="idle"
        {...props}
      />
    </UIProvider>
  );
  await userEvent.click(screen.getByTestId("agent-profile-avatar"));
  return onSave;
}

const pick = async (name: string) => userEvent.click(await screen.findByRole("button", { name }));
const done = () => userEvent.click(screen.getByTestId("agent-look-done"));

describe("AgentAvatarEditor", () => {
  // The bodies have their own chunk. The first import is slow, so it is not part of a wait.
  beforeAll(async () => {
    await import("../agent-look/body-chunk");
  });

  it.each([
    { avatar: "generated", seed: "triage" },
    { avatar: "generated", seed: "triage.4", generation: 1, color: "#8a5be0" },
    { avatar: "character", character: "robots/bolt", color: "#8a5be0" },
  ] as const)("Should write nothing when it closes on the look of now: %o", async appearance => {
    const onSave = await openChooser({ appearance });
    const style = appearance.avatar === "character" ? "Robots" : "Blobs";
    expect(screen.getByRole("button", { name: style })).toHaveAttribute("aria-pressed", "true");

    // A visit to another style and back gives the same look again.
    await pick("Animals");
    await pick(style);
    await done();

    expect(onSave).not.toHaveBeenCalled();
  });

  it("Should save another head on the same body", async () => {
    const onSave = await openChooser({ appearance: BOLT_ON_SAUCER, hasBody: true });
    await pick("Visor");
    expect(onSave).not.toHaveBeenCalled();
    await done();

    expect(onSave).toHaveBeenCalledExactlyOnceWith({
      ...BOLT_ON_SAUCER,
      character: "robots/visor",
    });
  });

  it("Should save another body, in its own color, below the same head", async () => {
    const onSave = await openChooser({ appearance: BOLT_ON_SAUCER, hasBody: true });
    await userEvent.click(screen.getByRole("tab", { name: /^Body/u }));
    await pick("Duck float");
    await pick("Teal");
    await done();

    expect(onSave).toHaveBeenCalledExactlyOnceWith({
      ...BOLT_ON_SAUCER,
      body: { id: "rides/duck", color: "#2aa8a8" },
    });
  });

  it("Should give no body to an on-demand agent, also with a random look", async () => {
    const onSave = await openChooser({
      appearance: { avatar: "character", character: "robots/bolt" },
    });
    expect(screen.queryByRole("tab")).not.toBeInTheDocument();
    await userEvent.click(screen.getByTestId("agent-look-random"));
    await done();

    const saved = onSave.mock.lastCall?.[0];
    expect(saved).toEqual({ avatar: "character", character: expect.any(String) });
    expect(saved.character).not.toBe("robots/bolt");
  });

  it("Should mark a head that another agent has, reach it with the arrows and still pick it", async () => {
    const onSave = await openChooser({
      appearance: { avatar: "character", character: "robots/magnet" },
      looksInUse: [
        {
          name: "ops",
          label: "Ops",
          appearance: { avatar: "character", character: "robots/bolt" },
        },
      ],
    });
    // Orbit is the head of a normal session.
    expect(screen.queryByRole("button", { name: /Orbit/u })).not.toBeInTheDocument();

    screen.getByRole("button", { name: "Magnet" }).focus();
    await userEvent.keyboard("{ArrowRight}");
    expect(screen.getByRole("button", { name: "Bolt, also used by Ops" })).toHaveFocus();
    await userEvent.keyboard("{Enter}");
    await done();

    expect(onSave).toHaveBeenCalledExactlyOnceWith({
      avatar: "character",
      character: "robots/bolt",
    });
  });
});
