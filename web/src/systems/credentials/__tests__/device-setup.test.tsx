// Suite: approval devices on a page (UT-015)
// Invariant: a page becomes an approval device only after a system check. A canceled check sends
// nothing. The daemon's list decides if the setup is confirmed, refused or expired. A page confirms
// another device with its own key, or without one only on the computer before any device approves.
// Boundary IN: the credentials adapter and the browser's key API.
// Boundary OUT: HTTP, and the check of a signature, which the daemon owns.
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ReactElement } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { runtimeIdentityFixture } from "@/systems/status/mocks/fixtures";

import { DeviceConfirmationsBellSection } from "../components/device-confirmations-bell-section";
import { DeviceSetupDialog } from "../components/device-setup-dialog";
import { OnePasswordView } from "../components/one-password-view";
import { useComputersDeviceConfirmations } from "../hooks/use-device-confirmations";
import {
  activeApproverFixture,
  credentialSourceFixture,
  pageKeyFixture,
  pendingApproverFixture,
  signingContextFixture,
} from "../mocks/fixtures";
import { assertionFixture, attestationFixture } from "../mocks/system-check";
import type { CredentialApprover } from "../types";

vi.mock("../adapters/credentials-api", async importOriginal => ({
  ...(await importOriginal<typeof import("../adapters/credentials-api")>()),
  addCredentialApprover: vi.fn(),
  confirmCredentialApprover: vi.fn(),
  createCredentialChallenge: vi.fn(),
  fetchCredentialApprovers: vi.fn(),
  fetchCredentialSigningContext: vi.fn(),
  fetchCredentialSource: vi.fn(),
  removeCredentialApprover: vi.fn(),
}));

import {
  addCredentialApprover,
  confirmCredentialApprover,
  createCredentialChallenge,
  fetchCredentialApprovers,
  fetchCredentialSigningContext,
  fetchCredentialSource,
  removeCredentialApprover,
} from "../adapters/credentials-api";

vi.mock("@/systems/status/adapters/daemon-api", async importOriginal => ({
  ...(await importOriginal<typeof import("@/systems/status/adapters/daemon-api")>()),
  fetchRuntimeIdentity: vi.fn(),
}));

import { fetchRuntimeIdentity } from "@/systems/status/adapters/daemon-api";

const keys = { create: vi.fn(), get: vi.fn() };
const originalCredentials = Object.getOwnPropertyDescriptor(navigator, "credentials");
const REGISTRATION = "cmVnaXN0cmF0aW9u";
const own = (overrides: Partial<CredentialApprover> = {}) =>
  pendingApproverFixture({ key_id: "cak_page", this_device: true, ...overrides }, "This page");

function daemonHas({
  context = signingContextFixture({ this_device: [] }),
  approvers = [],
}: {
  context?: ReturnType<typeof signingContextFixture>;
  approvers?: CredentialApprover[];
}) {
  vi.mocked(fetchCredentialSigningContext).mockResolvedValue(context);
  vi.mocked(fetchCredentialApprovers).mockResolvedValue(approvers);
}

function renderWithClient(ui: ReactElement) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(<QueryClientProvider client={client}>{ui}</QueryClientProvider>);
  return { user: userEvent.setup(), reread: () => act(() => client.invalidateQueries()) };
}

const renderDialog = () =>
  renderWithClient(<DeviceSetupDialog computerId="local" onOpenChange={vi.fn()} open />);
const renderVault = () => renderWithClient(<OnePasswordView computerId="local" />);

beforeEach(() => {
  vi.resetAllMocks();
  vi.stubGlobal("PublicKeyCredential", {
    isUserVerifyingPlatformAuthenticatorAvailable: () => Promise.resolve(true),
  });
  Object.defineProperty(navigator, "credentials", { configurable: true, value: keys });
  vi.mocked(createCredentialChallenge).mockResolvedValue(REGISTRATION);
  vi.mocked(fetchCredentialSource).mockResolvedValue(credentialSourceFixture());
  keys.create.mockResolvedValue(attestationFixture());
  keys.get.mockResolvedValue(assertionFixture());
});

afterEach(() => {
  vi.unstubAllGlobals();
  if (originalCredentials) Object.defineProperty(navigator, "credentials", originalCredentials);
  else Reflect.deleteProperty(navigator, "credentials");
});

describe("DeviceSetupDialog", () => {
  it("Should set up the first device after one system check", async () => {
    daemonHas({
      context: signingContextFixture({
        admission: "open",
        active_approvers: 0,
        this_device: [],
      }),
    });
    const active = activeApproverFixture({ key_id: "cak_page", this_device: true });
    vi.mocked(addCredentialApprover).mockImplementation(async () => {
      vi.mocked(fetchCredentialApprovers).mockResolvedValue([active]);
      return active;
    });
    const { user } = renderDialog();

    expect(await screen.findByText(/take the first place/)).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Continue" }));

    expect(await screen.findByText(/can approve now/)).toBeInTheDocument();
    expect(createCredentialChallenge).toHaveBeenCalledWith("local", "browser");
    expect(keys.create).toHaveBeenCalledTimes(1);
    expect(addCredentialApprover).toHaveBeenCalledWith(
      "local",
      expect.objectContaining({ registration: REGISTRATION })
    );
  });

  it("Should register the desktop app as an app, not as a browser", async () => {
    vi.stubGlobal("compozyShell", { platform: "darwin" });
    daemonHas({});
    vi.mocked(addCredentialApprover).mockResolvedValue(own());
    const { user } = renderDialog();

    await user.click(await screen.findByRole("button", { name: "Continue" }));

    await waitFor(() => expect(createCredentialChallenge).toHaveBeenCalledWith("local", "desktop"));
  });

  it("Should offer no setup in an app build that can't keep a key", async () => {
    vi.stubGlobal("compozyShell", { platform: "darwin" });
    vi.stubGlobal("PublicKeyCredential", {
      isUserVerifyingPlatformAuthenticatorAvailable: () => Promise.resolve(false),
    });
    daemonHas({});
    renderDialog();

    expect(await screen.findByText(/This app can't set up this device/)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Continue" })).not.toBeInTheDocument();
  });

  it("Should send nothing when the person closes the system check", async () => {
    daemonHas({});
    keys.create.mockRejectedValue(Object.assign(new Error("Closed"), { name: "NotAllowedError" }));
    const { user } = renderDialog();

    await user.click(await screen.findByRole("button", { name: "Continue" }));

    await waitFor(() => expect(keys.create).toHaveBeenCalled());
    await waitFor(() => expect(screen.getByRole("button", { name: "Continue" })).toBeEnabled());
    expect(addCredentialApprover).not.toHaveBeenCalled();
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
  });

  it("Should show the code until another device confirms it", async () => {
    daemonHas({ approvers: [activeApproverFixture()] });
    vi.mocked(addCredentialApprover).mockImplementation(async () => {
      vi.mocked(fetchCredentialApprovers).mockResolvedValue([activeApproverFixture(), own()]);
      return own();
    });
    const { user, reread } = renderDialog();

    // A stranger's key does not stay hidden.
    expect(await screen.findByText(/Iris's iPhone/)).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Continue" }));
    expect(
      await screen.findByText("Confirm this code on a device that already approves.")
    ).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Continue" })).not.toBeInTheDocument();

    vi.mocked(fetchCredentialApprovers).mockResolvedValue([
      activeApproverFixture(),
      own({ state: "active" }),
    ]);
    await reread();
    expect(await screen.findByText(/can approve now/)).toBeInTheDocument();
  });

  it.each([
    ["refused", 600_000, "This setup was refused."],
    ["expired", -1_000, "The time for this code ended."],
  ])("Should tell a setup that was %s", async (_end, timeLeft, text) => {
    // The setup began before a reload, so the page continues with its code.
    daemonHas({
      context: signingContextFixture({ this_device: [pageKeyFixture({ state: "pending" })] }),
      approvers: [own({ expires_at: new Date(Date.now() + timeLeft).toISOString() })],
    });
    const { reread } = renderDialog();
    await screen.findByText("Confirm this code on a device that already approves.");

    vi.mocked(fetchCredentialApprovers).mockResolvedValue([]);
    await reread();

    expect(await screen.findByText(text)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Try again" })).toBeInTheDocument();
  });

  it("Should offer no action while nothing is connected", async () => {
    daemonHas({
      context: signingContextFixture({
        admission: "never",
        active_approvers: 0,
        device_id: "macbook",
        this_device: [],
      }),
    });
    renderDialog();

    expect(await screen.findByText("Connect 1Password on Mac Studio first.")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Continue" })).not.toBeInTheDocument();
  });
});

describe("useComputersDeviceConfirmations", () => {
  function Confirmations() {
    return (
      <DeviceConfirmationsBellSection
        {...useComputersDeviceConfirmations(["local", "cmp_studio", "cmp_old"])}
      />
    );
  }

  it("Should confirm a device for another computer where this page can approve", async () => {
    vi.mocked(fetchRuntimeIdentity).mockImplementation(async (_signal, computerId) => ({
      ...runtimeIdentityFixture,
      capabilities: computerId === "cmp_old" ? [] : ["credentials.v1"],
    }));
    // This page has a key on the other computer only.
    vi.mocked(fetchCredentialSigningContext).mockImplementation(async computerId =>
      computerId === "cmp_studio"
        ? signingContextFixture({ device_id: "macbook" })
        : signingContextFixture({ computer_name: "MacBook Pro", this_device: [] })
    );
    vi.mocked(fetchCredentialApprovers).mockResolvedValue([
      activeApproverFixture(),
      pendingApproverFixture({ key_id: "cak_new" }, "Mac mini"),
    ]);
    const { user } = renderWithClient(<Confirmations />);

    const card = within(await screen.findByTestId("credential-device-confirm-cak_new"));
    expect(card.getByText("Let Mac mini approve passwords?")).toBeInTheDocument();
    expect(card.getByText(/for agents on Mac Studio/)).toBeInTheDocument();
    await user.click(card.getByRole("button", { name: "Codes match" }));

    await waitFor(() =>
      expect(confirmCredentialApprover).toHaveBeenCalledWith(
        "cmp_studio",
        "cak_new",
        "K7QM2XRT9BHD",
        expect.objectContaining({ webauthn: expect.anything() })
      )
    );
    expect(keys.get).toHaveBeenCalledTimes(1);
    expect(fetchCredentialApprovers).not.toHaveBeenCalledWith("local", expect.anything());
    expect(fetchCredentialSigningContext).not.toHaveBeenCalledWith("cmp_old", expect.anything());
  });
});

describe("OnePasswordView", () => {
  const card = () => screen.findByTestId("credential-device-confirm-cak_macbook");

  it("Should confirm another device with the key of this page", async () => {
    daemonHas({
      context: signingContextFixture(),
      approvers: [activeApproverFixture(), pendingApproverFixture()],
    });
    const { user } = renderVault();

    const pending = within(await card());
    expect(pending.getByText("Let MacBook Pro approve passwords?")).toBeInTheDocument();
    await user.click(pending.getByRole("button", { name: "Codes match" }));

    await waitFor(() =>
      expect(confirmCredentialApprover).toHaveBeenCalledWith(
        "local",
        "cak_macbook",
        "K7QM2XRT9BHD",
        expect.objectContaining({ webauthn: expect.anything() })
      )
    );
    expect(keys.get).toHaveBeenCalledTimes(1);
  });

  it("Should confirm the first device on the computer itself without a system check", async () => {
    daemonHas({
      context: signingContextFixture({
        admission: "open",
        active_approvers: 0,
        this_device: [],
      }),
      approvers: [pendingApproverFixture()],
    });
    const { user } = renderVault();

    await user.click(within(await card()).getByRole("button", { name: "Codes match" }));

    await waitFor(() =>
      expect(confirmCredentialApprover).toHaveBeenCalledWith(
        "local",
        "cak_macbook",
        "K7QM2XRT9BHD",
        undefined
      )
    );
    expect(keys.get).not.toHaveBeenCalled();
  });

  it("Should remove a device that the person does not know", async () => {
    daemonHas({
      context: signingContextFixture(),
      approvers: [activeApproverFixture(), pendingApproverFixture()],
    });
    const { user } = renderVault();

    await user.click(within(await card()).getByRole("button", { name: "Not my device" }));

    await waitFor(() =>
      expect(removeCredentialApprover).toHaveBeenCalledWith("local", "cak_macbook")
    );
    expect(keys.get).not.toHaveBeenCalled();
  });

  it("Should show no card on a page that can't confirm", async () => {
    daemonHas({ approvers: [activeApproverFixture(), pendingApproverFixture()] });
    renderVault();

    expect(await screen.findByRole("button", { name: "Set up this device" })).toBeInTheDocument();
    expect(screen.queryByTestId("credential-device-confirm-cak_macbook")).not.toBeInTheDocument();
  });

  it.each([
    ["", "connected"],
    ["credential_source_rejected", "rejected"],
    ["credential_source_rate_limited", "limited"],
    ["credential_source_unavailable", "offline"],
  ])("Should name the connection after the last read ended with '%s'", async (code, status) => {
    daemonHas({});
    vi.mocked(fetchCredentialSource).mockResolvedValue(
      credentialSourceFixture({ last_error_code: code })
    );
    renderVault();

    await waitFor(() =>
      expect(screen.getByTestId("vault-one-password-connection")).toHaveAttribute(
        "data-status",
        status
      )
    );
    expect(screen.getByText("Agents")).toBeInTheDocument();
  });
});
