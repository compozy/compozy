// Suite: Go menu curation across dock groups.
// Invariant: only a shared app outage collapses reasons. Every disabled command keeps its explanation.
// Boundary IN: GoMenu, the real dock order, registry context and menubar primitives.
// Boundary OUT: daemon availability evaluation and execution. MenubarCommandItem owns single-item projection.
import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";

import { Menubar, UIProvider } from "@compozy/ui";

import { CmdPaletteRegistryProvider } from "../../../contexts/cmd-palette-registry-context";
import type { ResolvedPaletteCommand } from "../../../lib/cmd-palette-types";
import {
  paletteRegistryFixture,
  resolvedPaletteCommand,
} from "../../../mocks/cmd-palette-fixtures";
import { GoMenu } from "../go-menu";

const reason = "requires an attached shell";
const terminal = resolvedPaletteCommand({
  id: "app.open.terminal",
  title: "Open Terminal",
  available: false,
  reason,
  chords: ["⌘T"],
});
const agents = resolvedPaletteCommand({
  id: "app.open.agents",
  title: "Open Agents",
  available: false,
  reason,
});
const loops = resolvedPaletteCommand({
  id: "app.open.loops",
  title: "Open Loops",
  available: false,
  reason,
});

function fixture(apps: ResolvedPaletteCommand[], onRun = vi.fn()) {
  const registry = paletteRegistryFixture([
    resolvedPaletteCommand({ id: "palette.open", title: "Command palette" }),
    ...apps,
    resolvedPaletteCommand({ id: "workspace.picker", title: "Workspace picker" }),
  ]);
  return (
    <UIProvider reducedMotion="never" skipAnimations>
      <CmdPaletteRegistryProvider registry={registry}>
        <Menubar>
          <GoMenu open onOpenChange={vi.fn()} onRun={onRun} />
        </Menubar>
      </CmdPaletteRegistryProvider>
    </UIProvider>
  );
}

function item(command: ResolvedPaletteCommand) {
  return screen.getByTestId(`os-menubar-command-${command.id}`);
}

describe("Go menu", () => {
  it("Should share one visible reason across disabled dock groups and restore local reasons on reconnect", async () => {
    const user = userEvent.setup();
    const onRun = vi.fn();
    const view = render(fixture([loops, agents, terminal], onRun));

    const menu = within(screen.getByTestId("os-menu-go"));
    expect(menu.getByText(reason)).toBeVisible();
    const rows = menu.getAllByRole("menuitem");
    expect(rows).toHaveLength(5);
    expect(rows[0]).toHaveAccessibleName("Command palette");
    expect(rows[1]).toHaveAccessibleName(/Open Terminal/);
    expect(rows[1]).toHaveTextContent("⌘T");
    expect(rows[2]).toHaveAccessibleName("Open Agents");
    expect(rows[3]).toHaveAccessibleName("Open Loops");
    expect(rows[4]).toHaveAccessibleName("Workspace picker");
    for (const command of [terminal, agents, loops]) {
      expect(item(command)).toHaveAttribute("aria-disabled", "true");
      expect(item(command)).toHaveAccessibleDescription(reason);
    }
    await user.click(item(terminal));
    expect(onRun).not.toHaveBeenCalled();

    view.rerender(fixture([{ ...terminal, available: true, reason: "" }, agents, loops], onRun));
    expect(within(item(agents)).getByText(reason)).toBeVisible();
    expect(within(item(loops)).getByText(reason)).toBeVisible();
    expect(item(terminal)).not.toHaveAccessibleDescription(reason);
    await user.click(item(terminal));
    expect(onRun).toHaveBeenCalledExactlyOnceWith(terminal.id);
  });

  it("Should keep distinct reasons and a lone app reason on their own rows", () => {
    const other = { ...terminal, reason: "requires a project" };
    const view = render(fixture([other, agents, loops]));
    for (const command of [other, agents, loops]) {
      expect(within(item(command)).getByText(command.reason)).toBeVisible();
    }

    view.rerender(fixture([terminal]));
    expect(within(item(terminal)).getByText(reason)).toBeVisible();
  });
});
