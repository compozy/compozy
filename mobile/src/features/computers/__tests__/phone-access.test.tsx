import { render, screen } from "@testing-library/react-native";

import { fixtureComputersByStatus, fixtureSession } from "@/data/fixtures";
import type { ComputerSnapshot } from "@/data/types";

import { ComputersList } from "../computers-list";
import { phoneAccess, setupMessage } from "../phone-access";
import { COMPUTERS_POLL_MS } from "../use-computers";

const { online, phoneAccessOff, routeStarting, routeFailed } = fixtureComputersByStatus;

function tab(...snapshots: ComputerSnapshot[]) {
  return (
    <ComputersList
      state={{ status: "ready", snapshots }}
      account={{ email: fixtureSession.email, provider: "apple" }}
      onShareSetup={jest.fn()}
    />
  );
}

describe("phone-access guide", () => {
  it("Should close when a computer reports a ready hosted route (UT-051)", async () => {
    await render(tab());
    expect(screen.getByText("Set up your computer")).toBeOnTheScreen();
    expect(screen.getByText("Sign in with Apple on your computer")).toBeOnTheScreen();

    await screen.rerender(tab(phoneAccessOff));
    expect(screen.getByText("Set up your computer")).toBeOnTheScreen();

    await screen.rerender(tab(routeStarting));
    expect(
      screen.getByLabelText(`Starting phone access on ${routeStarting.computer.name}…`)
    ).toBeOnTheScreen();

    await screen.rerender(tab(online));
    expect(screen.queryByText("Set up your computer")).toBeNull();
    expect(screen.getByText("Online")).toBeOnTheScreen();
  });

  it("Should load the computers often enough to close within 10 seconds", () => {
    expect(COMPUTERS_POLL_MS).toBeLessThan(10_000);
  });

  it("Should show a route that starts before a route that failed", () => {
    expect(phoneAccess([routeFailed, routeStarting]).status).toBe("starting");
    expect(phoneAccess([routeFailed])).toEqual({
      status: "failed",
      computerName: routeFailed.computer.name,
      diagnosis: routeFailed.computer.hostedRouteError,
    });
    expect(phoneAccess([routeFailed, online]).status).toBe("ready");
  });

  it("Should share the download page and the steps without the account email", () => {
    for (const [locale, route] of [
      ["en", "Hosted route"],
      ["pt-BR", "Rota hospedada"],
    ] as const) {
      const message = setupMessage("Apple", locale);
      expect(message).toContain("https://compozy.com/download");
      expect(message).toContain(route);
      expect(message).not.toContain(fixtureSession.email);
    }
  });
});
