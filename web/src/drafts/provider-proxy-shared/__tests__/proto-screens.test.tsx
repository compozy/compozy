// Suite: Provider proxy Usage prototype screens
// Invariant: Each reviewed scene starts at the step that its flow names, and its controls lead to
//            what they name.
// Owning layer: component (drafts/provider-proxy-shared)
import { UIProvider } from "@compozy/ui";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it } from "vitest";

import MenuBarPrototype from "../../provider-proxy-01-menu-bar/index.proto";
import UsagePrototype from "../../provider-proxy-02-usage/index.proto";
import UsageWindowPrototype from "../../provider-proxy-04-usage-window/index.proto";

function renderProto(ui: React.ReactElement) {
  return render(
    <UIProvider reducedMotion="never" skipAnimations>
      {ui}
    </UIProvider>
  );
}

describe("Provider proxy Usage prototype", () => {
  it("Should open an account that is not pinned yet, and pin it", async () => {
    const user = userEvent.setup();
    renderProto(<UsagePrototype role={null} state="account-open" />);
    await user.click(await screen.findByRole("button", { name: "Pin to menu bar" }));
    expect(screen.getByRole("button", { name: "Unpin" })).toBeInTheDocument();
  });

  it("Should show the window of the selected tab", async () => {
    const user = userEvent.setup();
    renderProto(<MenuBarPrototype role={null} state="count" />);
    expect(await screen.findByText(/^The redirect loop came from/)).toBeInTheDocument();
    await user.click(screen.getByRole("tab", { name: "Review PR #1609" }));
    expect(await screen.findByText(/^I found two things worth your call/)).toBeInTheDocument();
    expect(screen.queryByText(/^The redirect loop came from/)).toBeNull();
  });

  it("Should say once that a search has no result, in either view of the window", async () => {
    const user = userEvent.setup();
    renderProto(<UsageWindowPrototype role={null} state="accounts" />);
    await user.click(screen.getByRole("button", { name: "Show reset windows" }));
    await user.click(screen.getByRole("button", { name: "Search accounts" }));
    await user.type(screen.getByRole("textbox", { name: "Search accounts" }), "marketing");
    // jsdom applies no container query, so a second pane would be here at every width.
    expect(screen.getAllByRole("button", { name: "Clear search" })).toHaveLength(1);
  });
});
