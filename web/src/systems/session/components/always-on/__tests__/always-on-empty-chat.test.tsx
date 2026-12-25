import { getLocalePreference, setLocalePreference } from "@compozy/i18n";
import { cleanup, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";

import { UIProvider } from "@compozy/ui";

import { AlwaysOnEmptyChat, type AlwaysOnEmptyChatProps } from "../always-on-empty-chat";

function renderEmptyChat(overrides: Partial<AlwaysOnEmptyChatProps> = {}) {
  const onSelectPrompt = vi.fn();
  const onConnectApp = vi.fn();
  const result = render(
    <UIProvider reducedMotion="never" skipAnimations>
      <AlwaysOnEmptyChat
        agentLabel="Inbox Helper"
        appearance={{ avatar: "generated", seed: "inbox-helper" }}
        connectedTools={[
          { id: "gmail", name: "Gmail" },
          { id: "calendar", name: "Google Calendar" },
        ]}
        description="Follows up on quiet threads and drafts polite reminders."
        onConnectApp={onConnectApp}
        onSelectPrompt={onSelectPrompt}
        provider="claude"
        scopeLabel="User"
        {...overrides}
      />
    </UIProvider>
  );
  return { ...result, onSelectPrompt, onConnectApp };
}

describe("AlwaysOnEmptyChat", () => {
  it("Should render avatar, name, scope, connected tools readiness, and 3 starter cards with <= 10-word subtitles", async () => {
    const user = userEvent.setup();
    const { onSelectPrompt } = renderEmptyChat();

    expect(screen.getByTestId("always-on-empty-chat")).toBeVisible();
    expect(screen.getByRole("heading", { name: "Inbox Helper" })).toBeVisible();
    expect(screen.getByText("User")).toBeVisible();
    expect(
      screen.getByText("Follows up on quiet threads and drafts polite reminders.")
    ).toBeVisible();

    const tools = screen.getByTestId("always-on-empty-chat-tools");
    expect(within(tools).getByText("Gmail ready")).toBeVisible();
    expect(within(tools).getByText("Google Calendar ready")).toBeVisible();
    expect(within(tools).getByRole("button", { name: "Preview read" })).toBeVisible();

    const starters = within(screen.getByTestId("always-on-empty-chat-starters")).getAllByRole(
      "button"
    );
    expect(starters).toHaveLength(3);
    for (const card of starters) {
      const subtitle = card.querySelectorAll("span")[1]?.textContent ?? "";
      expect(subtitle.trim().split(/\s+/).length).toBeLessThanOrEqual(10);
    }

    await user.click(screen.getByRole("button", { name: /Run a read preview/i }));
    expect(onSelectPrompt).toHaveBeenCalledWith(expect.stringMatching(/read-only preview/i));
  });

  it("Should put the starter in the composer in the language of the interface", async () => {
    const user = userEvent.setup();
    const previous = getLocalePreference();
    setLocalePreference("pt-BR");
    try {
      const { onSelectPrompt } = renderEmptyChat({ connectedTools: [] });
      await user.click(screen.getByRole("button", { name: /Criar lembrete pessoal/ }));
      expect(onSelectPrompt).toHaveBeenCalledExactlyOnceWith(
        "Na sexta-feira às 10:00, me lembre de revisar minhas pendências."
      );
    } finally {
      cleanup();
      setLocalePreference(previous);
    }
  });

  it("Should show Connect an app when no external tools are connected and surface a contextual prompt for app-backed starters", async () => {
    const user = userEvent.setup();
    const { onConnectApp, onSelectPrompt } = renderEmptyChat({ connectedTools: [] });

    expect(screen.getByText("No external apps connected yet")).toBeVisible();
    await user.click(screen.getByRole("button", { name: "Connect an app" }));
    expect(onConnectApp).toHaveBeenCalledOnce();

    // Local reminder starter works immediately without apps.
    await user.click(screen.getByRole("button", { name: /Set a personal reminder/i }));
    expect(onSelectPrompt).toHaveBeenCalledWith(expect.stringMatching(/Remind me/i));
    expect(screen.queryByTestId("always-on-empty-chat-connect")).toBeNull();

    // App-backed starter guides the user to connect an app instead of failing silently.
    await user.click(screen.getByRole("button", { name: /Watch a connected app/i }));
    expect(screen.getByTestId("always-on-empty-chat-connect")).toBeVisible();
  });
});
