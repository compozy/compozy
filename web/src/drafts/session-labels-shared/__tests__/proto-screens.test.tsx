// Suite: Isolated Session Labels Proto screens (operator + viewer roles)
// Invariant: List, Kanban, and Settings Proto entries declare operator/viewer roles, compile cleanly
//            with real CompozyOS primitives, and enforce read-only viewer behavior when role="viewer".
// Owning layer: component (drafts/session-labels-shared)
import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { UIProvider } from "@compozy/ui";

import ListPrototype, { meta as listMeta } from "../../session-labels-01-list/index.proto";
import KanbanPrototype, { meta as kanbanMeta } from "../../session-labels-02-kanban/index.proto";
import SettingsPrototype, {
  meta as settingsMeta,
} from "../../session-labels-03-settings/index.proto";

function renderProto(ui: React.ReactElement) {
  return render(
    <UIProvider reducedMotion="never" skipAnimations>
      {ui}
    </UIProvider>
  );
}

describe("Session Labels Proto entries (operator + viewer roles)", () => {
  it("Should declare operator and viewer roles on List, Kanban, and Settings entries", () => {
    expect(listMeta.roles).toEqual(["operator", "viewer"]);
    expect(kanbanMeta.roles).toEqual(["operator", "viewer"]);
    expect(settingsMeta.roles).toEqual(["operator", "viewer"]);
  });

  it("Should render List prototype in operator mode and read-only viewer mode", () => {
    const op = renderProto(<ListPrototype state="populated" role="operator" />);
    expect(screen.getAllByText(/Fix login/i).length).toBeGreaterThan(0);
    expect(screen.getByPlaceholderText(/Message/i)).not.toBeDisabled();
    op.unmount();

    const viewer = renderProto(<ListPrototype state="populated" role="viewer" />);
    expect(screen.getAllByText(/Fix login/i).length).toBeGreaterThan(0);
    expect(screen.getByPlaceholderText(/Read-only session/i)).toBeDisabled();
    viewer.unmount();
  });

  it("Should render Kanban prototype in operator mode and read-only viewer mode", () => {
    const op = renderProto(<KanbanPrototype state="together" role="operator" />);
    expect(screen.getByRole("region", { name: /Urgent/i })).toBeInTheDocument();
    expect(screen.getAllByRole("button", { name: /Move .* to/i }).length).toBeGreaterThan(0);
    op.unmount();

    const viewer = renderProto(<KanbanPrototype state="together" role="viewer" />);
    expect(screen.getByRole("region", { name: /Urgent/i })).toBeInTheDocument();
    // Viewer role suppresses drag/move controls and exposes read-only banner.
    expect(screen.queryByRole("button", { name: /Move .* to/i })).not.toBeInTheDocument();
    expect(screen.getByText(/Read-only labels/i)).toBeInTheDocument();
    viewer.unmount();
  });

  it("Should render Settings prototype in operator mode and read-only viewer mode", () => {
    const op = renderProto(<SettingsPrototype state="catalog" role="operator" />);
    expect(screen.getAllByRole("button", { name: /New label/i }).length).toBeGreaterThan(0);
    expect(screen.getByRole("button", { name: /New group/i })).toBeEnabled();
    op.unmount();

    const viewer = renderProto(<SettingsPrototype state="catalog" role="viewer" />);
    expect(screen.getByText(/Priority/i)).toBeInTheDocument();
    expect(screen.getByText(/Read-only labels/i)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /New label/i })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /New group/i })).not.toBeInTheDocument();
    viewer.unmount();
  });
});
