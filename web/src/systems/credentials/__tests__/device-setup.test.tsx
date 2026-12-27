// Suite: approval devices on a page (UT-015), and Vault → 1Password (UT-012)
// Invariant: a page becomes an approval device only after a system check. A canceled check sends
// nothing. The daemon's list decides if the setup is confirmed, refused or expired. A page confirms
// another device with its own key, or without one only on the computer before any device approves.
// Vault shows each state of the connection, offers the action of each admission state, and keeps a
// token nowhere after the answer. Nothing sends a token again.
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
  credentialGrantFixture,
  credentialSourceFixture,
  credentialUseFixture,
  pageKeyFixture,
  pendingApproverFixture,
  signingContextFixture,
} from "../mocks/fixtures";
import { assertionFixture, attestationFixture } from "../mocks/system-check";
import type { CredentialApprover } from "../types";

vi.mock("../adapters/credentials-api", async importOriginal => ({
  ...(await importOriginal<typeof import("../adapters/credentials-api")>()),
  addCredentialApprover: vi.fn(),
  checkCredentialSource: vi.fn(),
  confirmCredentialApprover: vi.fn(),
  connectCredentialSource: vi.fn(),
  createCredentialChallenge: vi.fn(),
  disconnectCredentialSource: vi.fn(),
  fetchCredentialApprovers: vi.fn(),
  fetchCredentialGrants: vi.fn(),
  fetchCredentialSigningContext: vi.fn(),
  fetchCredentialSource: vi.fn(),
  fetchCredentialUses: vi.fn(),
  removeCredentialApprover: vi.fn(),
  revokeCredentialGrant: vi.fn(),
}));

vi.mock("@/systems/session/adapters/session-owner-api", async importOriginal => ({
  ...(await importOriginal<typeof import("@/systems/session/adapters/session-owner-api")>()),
  fetchSessionById: vi.fn(),
}));

import {
  addCredentialApprover,
  checkCredentialSource,
  confirmCredentialApprover,
  connectCredentialSource,
  createCredentialChallenge,
  CredentialsApiError,
  disconnectCredentialSource,
  fetchCredentialApprovers,
  fetchCredentialGrants,
  fetchCredentialSigningContext,
  fetchCredentialSource,
  fetchCredentialUses,
  removeCredentialApprover,
  revokeCredentialGrant,
} from "../adapters/credentials-api";
import { fetchSessionById } from "@/systems/session/adapters/session-owner-api";
import { primarySessionFixture } from "@/systems/session/mocks/fixtures";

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
  return { client, user: userEvent.setup(), reread: () => act(() => client.invalidateQueries()) };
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
  vi.mocked(fetchCredentialGrants).mockResolvedValue([]);
  vi.mocked(fetchCredentialUses).mockResolvedValue({ uses: [], next_cursor: "" });
  vi.mocked(removeCredentialApprover).mockResolvedValue(undefined);
  vi.mocked(fetchSessionById).mockResolvedValue({ ...primarySessionFixture, name: "Deploy infra" });
  keys.create.mockResolvedValue(attestationFixture());
  keys.get.mockResolvedValue(assertionFixture());
});

afterEach(() => {
  vi.useRealTimers();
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

  it("Should show the last good read, not the check that failed after it", async () => {
    daemonHas({});
    vi.mocked(fetchCredentialSource).mockResolvedValue(
      credentialSourceFixture({
        checked_at: "2026-03-02T11:00:00Z",
        last_read_at: "2026-03-02T10:00:00Z",
        last_error_code: "credential_source_rate_limited",
      })
    );
    renderVault();

    const warning = (await screen.findByText(/Last good read:/)).closest("[role=alert]");
    expect(warning?.querySelector("time")).toHaveAttribute("datetime", "2026-03-02T10:00:00Z");
  });
});

describe("OnePasswordView connection", () => {
  const TOKEN = "synthetic-service-account-token";
  const notConnected = { ...credentialSourceFixture(), source: null };
  const connection = () => within(screen.getByTestId("vault-one-password-connection"));
  const refused = new CredentialsApiError(
    "1Password refused the token.",
    409,
    "credential_source_rejected"
  );

  beforeEach(() => daemonHas({}));

  it("Should connect with a pasted token and keep the token nowhere", async () => {
    vi.mocked(fetchCredentialSource).mockResolvedValue(notConnected);
    vi.mocked(connectCredentialSource).mockRejectedValueOnce(refused);
    const { client, user } = renderVault();

    const field = await screen.findByLabelText("Service account token");
    expect(field).toHaveAttribute("type", "password");
    expect(connection().getByText("op vault create Agents")).toBeInTheDocument();
    const connect = connection().getByRole("button", { name: "Connect" });
    expect(connect).toBeDisabled();
    await user.type(field, TOKEN);
    await user.click(connect);

    expect(await connection().findByText("1Password refused the token.")).toBeInTheDocument();
    expect(field).toHaveValue("");

    vi.mocked(connectCredentialSource).mockImplementationOnce(async () => {
      vi.mocked(fetchCredentialSource).mockResolvedValue(credentialSourceFixture());
      return { source: credentialSourceFixture().source!, warnings: ["write_permission"] };
    });
    await user.type(field, TOKEN);
    await user.click(connect);

    expect(await connection().findByText("Agents")).toBeInTheDocument();
    expect(connection().getByText(/This token can also change the vault/)).toBeInTheDocument();
    expect(connectCredentialSource).toHaveBeenLastCalledWith("local", "default", TOKEN, false);
    const kept = JSON.stringify([
      client
        .getQueryCache()
        .getAll()
        .map(query => [query.queryKey, query.state]),
      client
        .getMutationCache()
        .getAll()
        .map(mutation => mutation.state),
    ]);
    expect(kept).not.toContain(TOKEN);
  });

  it.each([
    ["was saved", "2", null],
    ["is not visible", "1", /No answer came/],
  ])(
    "Should read the connection after a lost answer whose change %s",
    async (_outcome, revision, text) => {
      vi.mocked(connectCredentialSource).mockImplementation(async () => {
        vi.mocked(fetchCredentialSource).mockResolvedValue(credentialSourceFixture({ revision }));
        throw new TypeError("Failed to fetch");
      });
      const { user } = renderVault();

      await user.click(await screen.findByRole("button", { name: "Replace token" }));
      const dialog = within(await screen.findByTestId("credential-token-dialog"));
      await user.type(dialog.getByLabelText("Service account token"), TOKEN);
      await user.click(dialog.getByRole("button", { name: "Replace token" }));

      if (text) expect(await dialog.findByText(text)).toBeInTheDocument();
      else
        await waitFor(() =>
          expect(screen.queryByTestId("credential-token-dialog")).not.toBeInTheDocument()
        );
      expect(connectCredentialSource).toHaveBeenCalledTimes(1);
    }
  );

  it("Should check the connection now, and disconnect it after a question", async () => {
    vi.mocked(checkCredentialSource).mockResolvedValue(credentialSourceFixture().source!);
    vi.mocked(disconnectCredentialSource).mockImplementation(async () => {
      vi.mocked(fetchCredentialSource).mockResolvedValue(notConnected);
    });
    const { user } = renderVault();

    await user.click(await screen.findByRole("button", { name: "Check now" }));
    await waitFor(() => expect(checkCredentialSource).toHaveBeenCalledWith("local", "default"));

    await user.click(screen.getByRole("button", { name: "Disconnect" }));
    const dialog = within(await screen.findByRole("dialog"));
    expect(dialog.getByText(/Active access ends and open requests close/)).toBeInTheDocument();
    expect(disconnectCredentialSource).not.toHaveBeenCalled();
    await user.click(dialog.getByRole("button", { name: "Disconnect" }));

    expect(await screen.findByLabelText("Service account token")).toBeInTheDocument();
    expect(disconnectCredentialSource).toHaveBeenCalledWith("local", "default");
  });

  it("Should offer no change on a page that can't manage the computer", async () => {
    daemonHas({
      context: signingContextFixture({
        active_approvers: 0,
        device_id: "macbook",
        this_device: [],
      }),
    });
    vi.mocked(fetchCredentialSource).mockRejectedValue(
      new CredentialsApiError("Only the operator can do this.", 403, "credential_operator_only")
    );
    renderVault();

    expect(
      await connection().findByText(/Change it on Mac Studio, in Vault → 1Password/)
    ).toBeInTheDocument();
    expect(connection().queryByRole("button")).not.toBeInTheDocument();
    expect(
      await screen.findByText(/No device can approve. Start again on Mac Studio/)
    ).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Start again" })).not.toBeInTheDocument();
  });
});

describe("OnePasswordView devices", () => {
  const devices = () => within(screen.getByTestId("vault-one-password-devices"));
  const remote = { device_id: "macbook" };
  const oldPort = pageKeyFixture({ key_id: "cak_old", origin: "http://localhost:1" });

  it.each([
    ["never", 0, {}, "text", "Connect 1Password on this computer first."],
    ["never", 0, remote, "text", "Connect 1Password on Mac Studio first."],
    ["open", 0, {}, "button", "Set up this device"],
    ["open", 0, remote, "button", "Set up this device"],
    ["done", 1, {}, "button", "Set up this device"],
    ["done", 1, remote, "button", "Set up this device"],
    ["done", 0, {}, "button", "Start again"],
    ["done", 1, { this_device: [oldPort] }, "button", "Start again"],
  ])(
    "Should offer the action of admission %s with %i active devices and %o",
    async (admission, active_approvers, context, kind, name) => {
      daemonHas({
        context: signingContextFixture({
          admission,
          active_approvers,
          this_device: [],
          ...context,
        }),
      });
      renderVault();

      expect(
        kind === "button"
          ? await screen.findByRole("button", { name })
          : await screen.findByText(name)
      ).toBeInTheDocument();
      expect(devices().queryAllByRole("button")).toHaveLength(kind === "button" ? 1 : 0);
    }
  );

  it("Should start again with the token after it tells what ends", async () => {
    daemonHas({ context: signingContextFixture({ active_approvers: 0, this_device: [] }) });
    vi.mocked(connectCredentialSource).mockImplementation(async () => {
      daemonHas({
        context: signingContextFixture({
          admission: "open",
          active_approvers: 0,
          this_device: [],
        }),
      });
      return { source: credentialSourceFixture({ revision: "2" }).source!, warnings: [] };
    });
    const { user } = renderVault();

    await user.click(await screen.findByRole("button", { name: "Start again" }));
    const dialog = within(await screen.findByTestId("credential-token-dialog"));
    expect(dialog.getByText(/removes all approval devices/)).toBeInTheDocument();
    await user.type(dialog.getByLabelText("Service account token"), "synthetic-token");
    await user.click(dialog.getByRole("button", { name: "Start again" }));

    expect(await screen.findByRole("button", { name: "Set up this device" })).toBeInTheDocument();
    expect(connectCredentialSource).toHaveBeenCalledWith(
      "local",
      "default",
      "synthetic-token",
      true
    );
  });

  it("Should show a new device on an idle page", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    daemonHas({ context: signingContextFixture(), approvers: [activeApproverFixture()] });
    renderVault();
    expect(await screen.findByText("Iris's iPhone")).toBeInTheDocument();

    vi.mocked(fetchCredentialApprovers).mockResolvedValue([
      activeApproverFixture(),
      pendingApproverFixture(),
    ]);
    await act(() => vi.advanceTimersByTimeAsync(10_000));

    expect(await screen.findByTestId("credential-device-confirm-cak_macbook")).toBeInTheDocument();
  });

  it("Should approve from this page soon after another device confirms it", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    daemonHas({
      context: signingContextFixture({ this_device: [pageKeyFixture({ state: "pending" })] }),
      approvers: [activeApproverFixture(), own(), pendingApproverFixture()],
    });
    renderVault();
    expect(await screen.findByRole("button", { name: "Set up this device" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Codes match" })).not.toBeInTheDocument();

    daemonHas({
      context: signingContextFixture(),
      approvers: [activeApproverFixture(), own({ state: "active" }), pendingApproverFixture()],
    });
    await act(() => vi.advanceTimersByTimeAsync(3_000));

    // Only a page with an active key can confirm another device.
    expect(await screen.findByRole("button", { name: "Codes match" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Set up this device" })).not.toBeInTheDocument();
  });

  it("Should mark this device and ask before it removes one that approves", async () => {
    const page = activeApproverFixture({
      key_id: "cak_page",
      kind: "browser",
      name: "Chrome (macOS)",
      this_device: true,
    });
    daemonHas({ context: signingContextFixture(), approvers: [page] });
    const { user } = renderVault();

    const row = within(await screen.findByTestId("credential-device-cak_page"));
    expect(row.getByText("This device")).toBeInTheDocument();
    expect(screen.getByText(/Add a second device/)).toBeInTheDocument();

    await user.click(row.getByRole("button", { name: "Remove Chrome (macOS)" }));
    const dialog = within(await screen.findByRole("dialog"));
    expect(dialog.getByText(/This is the last device that can approve/)).toBeInTheDocument();
    expect(removeCredentialApprover).not.toHaveBeenCalled();
    await user.click(dialog.getByRole("button", { name: "Remove" }));

    await waitFor(() => expect(removeCredentialApprover).toHaveBeenCalledWith("local", "cak_page"));
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
  });

  it("Should show the code of a device that this page can't confirm", async () => {
    daemonHas({ approvers: [activeApproverFixture(), pendingApproverFixture()] });
    renderVault();

    const row = within(await screen.findByTestId("credential-device-cak_macbook"));
    expect(row.getByText("Waits for confirmation")).toBeInTheDocument();
    expect(row.getByText("K7QM 2XRT 9BHD")).toBeInTheDocument();
    expect(row.queryByRole("button", { name: "Codes match" })).not.toBeInTheDocument();
  });
});

describe("OnePasswordView access", () => {
  beforeEach(() => daemonHas({ context: signingContextFixture() }));

  it("Should show the active access and revoke it", async () => {
    vi.mocked(fetchCredentialGrants).mockResolvedValue([credentialGrantFixture()]);
    vi.mocked(revokeCredentialGrant).mockImplementation(async () => {
      vi.mocked(fetchCredentialGrants).mockResolvedValue([]);
    });
    const { user } = renderVault();

    const row = within(await screen.findByTestId("credential-access-cgr_db"));
    expect(row.getByText("Prod DB")).toBeInTheDocument();
    expect(row.getByText("username and password")).toBeInTheDocument();
    expect(await row.findByText("Deploy infra")).toBeInTheDocument();
    expect(row.getByText("3 uses")).toBeInTheDocument();
    expect(row.getByText("Expires in 3h")).toBeInTheDocument();
    await user.click(row.getByRole("button", { name: "Revoke Prod DB" }));

    expect(await screen.findByText("Nothing is open now.")).toBeInTheDocument();
    expect(revokeCredentialGrant).toHaveBeenCalledWith("local", "cgr_db");
  });

  it("Should read the history page by page", async () => {
    vi.mocked(fetchCredentialUses).mockImplementation(async (_computer, _profile, cursor) =>
      cursor === ""
        ? { uses: [credentialUseFixture()], next_cursor: "older" }
        : {
            uses: [
              credentialUseFixture({
                use_id: "cus_sudo",
                destination: JSON.stringify({ kind: "prompt", program: "sudo" }),
                result: "failed",
                error_code: "interrupted",
              }),
            ],
            next_cursor: "",
          }
    );
    const { user } = renderVault();

    const latest = within(await screen.findByTestId("credential-use-cus_aws"));
    expect(latest.getByText("AWS Production")).toBeInTheDocument();
    expect(latest.getByText("one-time code")).toBeInTheDocument();
    expect(latest.getByText("./scripts/aws-login.sh --account 'prod east'")).toBeInTheDocument();
    expect(latest.getByText("Approved on Iris's iPhone")).toBeInTheDocument();
    expect(latest.getByText("Delivered")).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "Show more" }));
    const older = within(await screen.findByTestId("credential-use-cus_sudo"));
    expect(older.getByText("Hidden prompt of sudo")).toBeInTheDocument();
    expect(older.getByText("Failed")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Show more" })).not.toBeInTheDocument();
  });
});
