import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { ComputersThisComputerSection } from "../computers-this-computer-section";
import { PhoneAppRow } from "../phone-app-row";
import { useLocalRemoteControls } from "../../hooks/use-local-remote-controls";
import { toLocalComputerView } from "../../lib/computer-view";
import { phoneAppLinks } from "../../lib/phone-app-links";
import type { AccountStateFixture } from "../../lib/remote-computers-types";

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

const PRO_ACCOUNT: AccountStateFixture = {
  signedIn: true,
  accountId: "acc-1",
  name: "Pedro",
  email: "pedro@example.com",
  provider: "google",
  source: "session",
  tokenName: null,
  marketingOptIn: false,
  installationLinked: true,
  plan: "pro",
  remoteComputersUsed: 1,
  remoteComputersLimit: 10,
  cloudRoutesUsed: 0,
  cloudRoutesLimit: 5,
  paymentIssue: false,
  cancelAtPeriodEnd: false,
  renewsAt: null,
  endsAt: null,
  formerSubscriber: false,
  cloudUnreachable: false,
  hostedRouteGraceDaysLeft: null,
};

function ThisComputerHarness({ currentDeviceIsAdmin = true }: { currentDeviceIsAdmin?: boolean }) {
  const localRemote = useLocalRemoteControls({
    signedIn: true,
    currentDeviceId: "dev-desktop",
    currentDeviceIsAdmin,
  });
  const local = toLocalComputerView(
    {
      run_agents: true,
      load_balancing: false,
      distribute_subagents: false,
      load_balancing_weight: 50,
    },
    { name: "Studio Mac", remote: localRemote.remoteStatus }
  );

  return (
    <ComputersThisComputerSection
      account={PRO_ACCOUNT}
      defaultDevicesOpen
      devices={localRemote.localDevices}
      hasRemoteComputers
      local={local}
      onApprovePending={approvalId => localRemote.handleApproveLocalPending(approvalId)}
      onDenyPending={approvalId => localRemote.handleDenyLocalPending(approvalId)}
      onRequestRevokeDevice={localRemote.setRevokeTarget}
      onRequestToggleRunAgents={() => undefined}
      onToggleDeviceScope={localRemote.handleToggleLocalDeviceScope}
      onToggleHostedRoute={localRemote.handleToggleHostedRoute}
      onToggleRemoteEnabled={localRemote.handleToggleRemoteEnabled}
      onToggleRequireApproval={localRemote.handleToggleRequireApproval}
      pendingApprovals={localRemote.localPendingApprovals}
    />
  );
}

describe("This computer → Devices approvals & Hosted route (U1)", () => {
  beforeEach(() => {
    vi.stubGlobal("EventSource", undefined);
  });

  afterEach(() => {
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
  });

  it("displays pending browser approval and approves via admin-signed POST /api/account/approvals/{id}/decision", async () => {
    const user = userEvent.setup();
    const decisions: Array<{ path: string; body: unknown }> = [];
    const patches: Array<{ path: string; body: unknown }> = [];
    let cloudRouteOn = false;

    vi.stubGlobal(
      "fetch",
      vi.fn<typeof globalThis.fetch>().mockImplementation(async (input, init) => {
        const request = input instanceof Request ? input : new Request(String(input), init);
        const path = new URL(request.url, window.location.origin).pathname;

        if (path === "/api/remote" && request.method === "GET") {
          return jsonResponse({
            enabled: true,
            computer_id: "cmp-studio",
            require_device_approval: true,
            cloud_route: {
              enabled: cloudRouteOn,
              state: cloudRouteOn ? "ready" : "off",
              hostname: cloudRouteOn ? "studio.compozy.run" : null,
            },
            direct: { enabled: true, addresses: [] },
          });
        }
        if (path === "/api/remote" && request.method === "PATCH") {
          const body = (await request.json()) as {
            cloud_route?: boolean;
            require_device_approval?: boolean;
          };
          patches.push({ path, body });
          if (typeof body.cloud_route === "boolean") cloudRouteOn = body.cloud_route;
          return jsonResponse({
            enabled: true,
            computer_id: "cmp-studio",
            require_device_approval: body.require_device_approval ?? true,
            cloud_route: {
              enabled: cloudRouteOn,
              state: cloudRouteOn ? "ready" : "off",
              hostname: cloudRouteOn ? "studio.compozy.run" : null,
            },
            direct: { enabled: true, addresses: [] },
          });
        }
        if (path === "/api/remote/devices") {
          return jsonResponse({
            devices: [
              {
                id: "dev-desktop",
                name: "MacBook Pro",
                admin: true,
                scopes: ["sessions:operate", "terminal:operate"],
                approvals: [],
              },
            ],
          });
        }
        if (path === "/api/account/devices") {
          return jsonResponse({
            devices: [
              {
                id: "dev-desktop",
                name: "MacBook Pro",
                kind: "desktop",
                admin: true,
                this_device: true,
              },
            ],
          });
        }
        if (path === "/api/account/approvals") {
          return jsonResponse({
            approvals: [
              {
                id: "apr-iphone-1",
                computer_id: "cmp-studio",
                device_name: "iPhone (Safari)",
                device_kind: "browser",
                jkt: "jkt-fingerprint-1234",
                created_at: new Date().toISOString(),
                state: "pending",
              },
            ],
          });
        }
        if (path === "/api/account/approvals/apr-iphone-1/decision" && request.method === "POST") {
          decisions.push({ path, body: await request.json() });
          return jsonResponse({ id: "apr-iphone-1", state: "decided" });
        }
        return jsonResponse({}, 404);
      })
    );

    const queryClient = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });

    render(
      <QueryClientProvider client={queryClient}>
        <ThisComputerHarness currentDeviceIsAdmin />
      </QueryClientProvider>
    );

    await expect(screen.findByText("iPhone (Safari)")).resolves.toBeVisible();
    expect(screen.getByText("1 waiting for approval")).toBeInTheDocument();

    // Approve through the admin-signed decision API.
    await user.click(screen.getByRole("button", { name: "Approve" }));
    await waitFor(() => expect(decisions).toHaveLength(1));
    expect(decisions[0]).toEqual({
      path: "/api/account/approvals/apr-iphone-1/decision",
      body: { approve: true },
    });

    // Toggle Hosted route ON and verify Hosted route ready + hostname renders.
    await user.click(screen.getByRole("switch", { name: "Hosted route" }));
    await waitFor(() =>
      expect(
        patches.some(item => (item.body as { cloud_route?: boolean }).cloud_route === true)
      ).toBe(true)
    );
    await expect(screen.findByText("Hosted route ready")).resolves.toBeVisible();
    expect(screen.getByText("studio.compozy.run")).toBeInTheDocument();
    // The computer accepts phones, but no store has the phone app yet.
    expect(screen.queryByText("Get the CompozyOS app")).not.toBeInTheDocument();
  });

  it("explains remote access that did not start and links again when its keys are missing", async () => {
    const user = userEvent.setup();
    const message =
      "The remote access keys of this computer are missing. Link this computer again.";
    let enabled = true;
    let links = 0;

    vi.stubGlobal(
      "fetch",
      vi.fn<typeof globalThis.fetch>().mockImplementation(async (input, init) => {
        const request = input instanceof Request ? input : new Request(String(input), init);
        const path = new URL(request.url, window.location.origin).pathname;

        if (path === "/api/remote/link") {
          links += 1;
          return jsonResponse({ computer_id: "cmp-linked", name: "Studio Mac", enabled: true });
        }
        if (path === "/api/remote") {
          if (request.method === "PATCH") {
            const body = (await request.json()) as { enabled?: boolean };
            if (body.enabled) {
              return jsonResponse({ code: "remote_keys_missing", error: message }, 409);
            }
            enabled = false;
          }
          return jsonResponse({
            enabled,
            computer_id: "cmp-studio",
            require_device_approval: false,
            ...(enabled ? { diagnosis: { code: "remote_keys_missing", message } } : {}),
            cloud_route: { enabled: false, state: "off", hostname: null },
            direct: { enabled: false },
          });
        }
        if (path === "/api/remote/devices" || path === "/api/account/devices") {
          return jsonResponse({ devices: [] });
        }
        if (path === "/api/account/approvals") return jsonResponse({ approvals: [] });
        return jsonResponse({}, 404);
      })
    );

    const queryClient = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });
    render(
      <QueryClientProvider client={queryClient}>
        <ThisComputerHarness />
      </QueryClientProvider>
    );

    await expect(screen.findByText(message)).resolves.toBeVisible();
    const access = screen.getByRole("switch", { name: "Remote access" });
    await user.click(access);
    await waitFor(() => expect(access).not.toBeChecked());
    expect(screen.queryByText(message)).not.toBeInTheDocument();
    await user.click(access);
    await waitFor(() => expect(links).toBe(1));
  });
});

describe("Phone app store links", () => {
  it("links each store only after its listing is published", () => {
    const { container, rerender } = render(<PhoneAppRow />);
    expect(container).toBeEmptyDOMElement();

    rerender(
      <PhoneAppRow
        links={phoneAppLinks({ appStoreId: null, googlePlayPackage: "com.compozy.app" })}
      />
    );
    const row = screen.getByRole("group", { name: "Get the CompozyOS app" });
    expect(within(row).getAllByRole("link")).toHaveLength(1);
    expect(within(row).getByRole("link", { name: "Google Play" })).toHaveAttribute(
      "href",
      "https://play.google.com/store/apps/details?id=com.compozy.app"
    );

    rerender(
      <PhoneAppRow links={phoneAppLinks({ appStoreId: "1234567890", googlePlayPackage: null })} />
    );
    expect(screen.getAllByRole("link")).toHaveLength(1);
    expect(screen.getByRole("link", { name: "App Store" })).toHaveAttribute(
      "href",
      "https://apps.apple.com/app/id1234567890"
    );
  });
});
