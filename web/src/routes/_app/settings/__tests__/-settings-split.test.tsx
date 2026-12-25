import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render, screen } from "@testing-library/react";
import { useState, type ReactNode } from "react";
import { describe, expect, it, vi } from "vitest";

import { parseSettingsWindowManagerSection } from "@/systems/os";
import {
  useLayoutsSettingsData,
  useShortcutsSettingsData,
  type LayoutsSettingsData,
  type ShortcutsSettingsData,
} from "@/systems/settings";
import { settingsHooksExtensionsSectionFixture } from "@/systems/settings/mocks/fixtures";
import { settingsWindowManagerSectionFixture } from "@/systems/settings/mocks/window-manager-fixtures";
import { profileFlowFromSearch, validateProfilesSettingsSearch } from "@/systems/profiles";

vi.mock("@/systems/settings", async importOriginal => {
  const original = await importOriginal<typeof import("@/systems/settings")>();
  return {
    ...original,
    useLayoutsSettingsData: vi.fn(() => ({ isPending: true })),
    useShortcutsSettingsData: vi.fn(() => ({ isPending: true })),
    useSettingsTopbar: vi.fn(),
  };
});

vi.mock("@tanstack/react-router", async importOriginal => {
  const original = await importOriginal<typeof import("@tanstack/react-router")>();
  return {
    ...original,
    Link: ({
      to,
      children,
      ...rest
    }: {
      to: string;
      children?: React.ReactNode;
      [key: string]: unknown;
    }) => (
      <a href={String(to)} {...(rest as Record<string, unknown>)}>
        {children}
      </a>
    ),
  };
});

import { PolicySection } from "../-extensions-policy-section";
import { ExtensionPalettePanel, ExtensionPalettePanels } from "../-extension-palette-panel";
import { HooksSection } from "../-hooks-section";
import { LayoutsSettingsPage } from "../-layouts-settings-page";
import { ShortcutsSettingsPage } from "../-shortcuts-settings-page";

const KEYBOARD = parseSettingsWindowManagerSection(settingsWindowManagerSectionFixture);

function withQueryClient(children: ReactNode) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return <QueryClientProvider client={client}>{children}</QueryClientProvider>;
}

function notesExtension() {
  const extension = settingsHooksExtensionsSectionFixture.installed?.find(
    item => item.name === "notes"
  );
  if (!extension) throw new Error("notes extension fixture is required");
  return extension;
}

function PolicyHarness() {
  const [draft, setDraft] = useState(settingsHooksExtensionsSectionFixture.config);
  return <PolicySection canMutate draft={draft} setDraft={setDraft} />;
}

describe("Settings route split", () => {
  it("Should normalize the profile lifecycle search contract", () => {
    // Invariant: names declared by profile commands survive the owning route decoder.
    // Owner: Profiles search normalization; canonical suite: this existing route case.
    const search = validateProfilesSettingsSearch({
      flow: " rename ",
      profile: " marketing ",
      new_name: " growth ",
      ignored: "value",
    });

    expect(search).toEqual({ flow: "rename", profile: "marketing", new_name: "growth" });
    expect(profileFlowFromSearch(search)).toEqual(search);
    expect(profileFlowFromSearch({ flow: "create", name: " dispatch-palette " })).toEqual({
      flow: "create",
      name: "dispatch-palette",
    });
  });

  it("Should omit invalid profile lifecycle search values", () => {
    expect(validateProfilesSettingsSearch({ flow: " ", profile: 42 })).toEqual({});
    expect(profileFlowFromSearch({ flow: " ", profile: "marketing" })).toBeUndefined();
  });

  it("Should render the rehosted layouts page without an active layouts router match", () => {
    render(<LayoutsSettingsPage />);

    expect(screen.getByTestId("settings-page-layouts-loading")).toBeInTheDocument();
  });

  it("Should keep the shortcut table and global hotkeys on Shortcuts, not on Layouts", () => {
    // Invariant: the keyboard surface lives on its own page; Layouts keeps window settings only.
    vi.mocked(useShortcutsSettingsData).mockReturnValueOnce({
      isPending: false,
      error: null,
      workspaceId: "workspace:alpha",
      workspaceName: "Alpha",
      clientId: "client:settings",
      keyboard: KEYBOARD,
      retry: vi.fn(),
    } satisfies ShortcutsSettingsData);
    const shortcuts = render(withQueryClient(<ShortcutsSettingsPage />));

    expect(screen.getByTestId("settings-page-shortcuts")).toBeInTheDocument();
    expect(screen.getByTestId("window-manager-shortcut-table")).toBeInTheDocument();
    expect(screen.getByTestId("window-manager-global-hotkeys")).toBeInTheDocument();
    shortcuts.unmount();

    vi.mocked(useLayoutsSettingsData).mockReturnValueOnce({
      isPending: false,
      error: null,
      workspaceId: "",
      profileName: "default",
      workspaceName: null,
      config: KEYBOARD.config,
      layout: null,
      profiles: [],
      retry: vi.fn(),
    } satisfies LayoutsSettingsData);
    render(withQueryClient(<LayoutsSettingsPage />));

    expect(screen.getByTestId("settings-page-layouts")).toBeInTheDocument();
    expect(screen.getByText("Window behavior")).toBeInTheDocument();
    expect(screen.queryByTestId("window-manager-shortcut-table")).not.toBeInTheDocument();
    expect(screen.queryByTestId("window-manager-global-hotkeys")).not.toBeInTheDocument();
  });

  it("Should show effective, dormant, and view palette contributions", () => {
    render(<ExtensionPalettePanel extension={notesExtension()} />);

    expect(screen.getByText("Capture note")).toBeInTheDocument();
    expect(screen.getByText("⌥⇧N")).toBeInTheDocument();
    expect(screen.getByText("Shortcut in use")).toBeInTheDocument();
    expect(
      screen.getByText("Default unavailable — conflicts with session.new")
    ).toBeInTheDocument();
    expect(screen.getByTestId("extension-palette-view-ext.notes.browse")).toHaveTextContent(
      "Browse notes"
    );
  });

  it("Should omit the Palette group when every extension has an empty palette", () => {
    render(
      <ExtensionPalettePanels
        extensions={[
          { ...notesExtension(), palette: { commands: [], views: [] } },
          { ...notesExtension(), name: "silent", palette: null },
        ]}
      />
    );

    expect(
      screen.queryByTestId("settings-page-extensions-palette-section")
    ).not.toBeInTheDocument();
    expect(screen.queryByTestId("extension-palette-notes")).not.toBeInTheDocument();
    expect(screen.queryByTestId("extension-palette-silent")).not.toBeInTheDocument();
  });

  it("Should keep the Palette group only for extensions that contribute commands or views", () => {
    render(
      <ExtensionPalettePanels
        extensions={[
          notesExtension(),
          { ...notesExtension(), name: "empty", palette: { commands: [], views: [] } },
        ]}
      />
    );

    expect(screen.getByTestId("settings-page-extensions-palette-section")).toBeInTheDocument();
    expect(screen.getByTestId("extension-palette-notes")).toBeInTheDocument();
    expect(screen.queryByTestId("extension-palette-empty")).not.toBeInTheDocument();
  });

  it("Should render exactly the four supported extension source and trust policy fields", () => {
    render(<PolicyHarness />);
    // The GitHub API URL sits behind the page's Advanced fold.
    fireEvent.click(screen.getByTestId("settings-advanced-toggle"));

    expect(
      screen.getByTestId("settings-page-extensions-policy-github-enabled")
    ).toBeInTheDocument();
    expect(
      screen.getByTestId("settings-page-extensions-policy-github-base-url")
    ).toBeInTheDocument();
    expect(screen.getByTestId("settings-page-extensions-policy-git-enabled")).toBeInTheDocument();
    expect(
      screen.getByTestId("settings-page-extensions-policy-allow-unverified")
    ).toBeInTheDocument();
    const controls = [...screen.getAllByRole("textbox"), ...screen.getAllByRole("switch")];
    expect(screen.getAllByRole("textbox")).toHaveLength(1);
    expect(screen.getAllByRole("switch")).toHaveLength(3);
    expect(controls).toHaveLength(4);
    expect(screen.queryByText(/allowed kinds|max scope|rate limit|watch interval/i)).toBeNull();
    expect(screen.queryByRole("spinbutton")).not.toBeInTheDocument();
  });

  it("Should keep the Hooks surface free of installed-extension management", () => {
    render(
      <HooksSection
        canMutate
        hookError={null}
        hooks={settingsHooksExtensionsSectionFixture.hooks ?? []}
        onToggle={vi.fn()}
        pendingHookName={null}
      />
    );

    expect(screen.getByTestId("settings-page-hooks-section")).toBeInTheDocument();
    expect(screen.queryByText(/installed extensions/i)).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /provenance|remove extension/i })).toBeNull();
  });
});
