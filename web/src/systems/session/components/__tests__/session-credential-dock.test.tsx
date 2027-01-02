// Suite: password requests above the composer (UT-014, and the dock's part of UT-015)
// Invariant: a request leaves the dock only with its result. Nothing dismisses it, nothing takes
// the focus, and only the open request has a decision, below its complete command. An approval
// signs the bytes on the screen and is sent once. When its answer is lost, the request is read.
// The time choices are those of the latest read.
// Boundary IN: the credentials adapter, the browser's key API and the composer around the dock.
// Boundary OUT: HTTP, pagination (credentials suite) and the check of a signature (daemon).
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { base64UrlToBytes, bytesToBase64Url } from "@/lib/base64url";
import { sha256 } from "@/systems/credentials/lib/credential-crypto";
import {
  closedCredentialRequest,
  credentialRequestFixture,
  databaseRequestFixture,
  pageKeyFixture,
  signingContextFixture,
} from "@/systems/credentials/mocks/fixtures";
import { assertionFixture, challengeOf } from "@/systems/credentials/mocks/system-check";
import type { CredentialProof, CredentialRequest } from "@/systems/credentials/types";
import { runtimeIdentityFixture } from "@/systems/status/mocks/fixtures";

import {
  CREDENTIAL_SESSION_ID,
  settledCredentialItem,
} from "../../mocks/session-credential-fixtures";
import { SessionCredentialDock } from "../session-credential-dock";
import { SessionCredentialDockView } from "../session-credential-dock-view";

vi.mock("@/systems/status/adapters/daemon-api", async importOriginal => ({
  ...(await importOriginal<typeof import("@/systems/status/adapters/daemon-api")>()),
  fetchRuntimeIdentity: vi.fn(),
}));
vi.mock("@/systems/credentials/adapters/credentials-api", async importOriginal => ({
  ...(await importOriginal<typeof import("@/systems/credentials/adapters/credentials-api")>()),
  approveCredentialRequest: vi.fn(),
  denyCredentialRequest: vi.fn(),
  fetchCredentialRequest: vi.fn(),
  fetchCredentialSigningContext: vi.fn(),
  fetchSessionCredentialRequests: vi.fn(),
}));

import {
  approveCredentialRequest,
  CredentialsApiError,
  denyCredentialRequest,
  fetchCredentialRequest,
  fetchCredentialSigningContext,
  fetchSessionCredentialRequests,
} from "@/systems/credentials/adapters/credentials-api";
import { fetchRuntimeIdentity } from "@/systems/status/adapters/daemon-api";

const systemCheck = vi.fn<(options?: CredentialRequestOptions) => Promise<Credential | null>>();
const originalCredentials = Object.getOwnPropertyDescriptor(navigator, "credentials");
let elapsed = 0;

const aws = credentialRequestFixture();
const database = databaseRequestFixture();

function daemonHolds(requests: CredentialRequest[], recent: CredentialRequest[] = []) {
  vi.mocked(fetchSessionCredentialRequests).mockResolvedValue({ requests, recent });
}

/** Lets the time pass in which a new or moved button ignores a press. */
function passGuard() {
  elapsed += 400;
}

function renderDock({ canAnswer = true }: { canAnswer?: boolean } = {}) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const tree = (key: string) => (
    <QueryClientProvider client={client}>
      <SessionCredentialDock
        canAnswer={canAnswer}
        enabled
        key={key}
        sessionId={CREDENTIAL_SESSION_ID}
        workspaceId=""
      />
      <textarea aria-label="Message" />
    </QueryClientProvider>
  );
  const view = render(tree("first"));
  return {
    changed: () => act(() => client.invalidateQueries()),
    reload: () => view.rerender(tree("second")),
    user: userEvent.setup(),
  };
}

const dock = () => screen.findByTestId("session-credential-dock");
const request = async ({ request_id }: CredentialRequest) =>
  within(await screen.findByTestId(`session-credential-request-${request_id}`));
const result = ({ request_id }: CredentialRequest) =>
  screen.findByTestId(`session-credential-result-${request_id}`);

async function approveButton(of: CredentialRequest) {
  const button = (await request(of)).getByRole("button", { name: "Approve" });
  await waitFor(() => expect(button).toBeEnabled());
  return button;
}

async function chooseTime(user: ReturnType<typeof userEvent.setup>, name: string) {
  await approveButton(aws);
  await user.click(screen.getByRole("combobox", { name: "How long the approval lasts" }));
  await user.click(await screen.findByRole("option", { name }));
  expect(await approvalTime()).toHaveTextContent(name);
}

const approvalTime = () => screen.findByRole("combobox", { name: "How long the approval lasts" });

function sentStatement(): { proof: CredentialProof; statement: Record<string, unknown> } {
  const proof = vi.mocked(approveCredentialRequest).mock.calls[0]![2];
  const bytes = base64UrlToBytes(proof.webauthn!.statement);
  return { proof, statement: JSON.parse(new TextDecoder().decode(bytes)) };
}

beforeEach(() => {
  vi.resetAllMocks();
  elapsed = 0;
  vi.spyOn(performance, "now").mockImplementation(() => 1_000 + elapsed);
  vi.stubGlobal("PublicKeyCredential", {
    isUserVerifyingPlatformAuthenticatorAvailable: () => Promise.resolve(true),
  });
  Object.defineProperty(navigator, "credentials", {
    configurable: true,
    value: { get: systemCheck },
  });
  systemCheck.mockResolvedValue(assertionFixture());
  vi.mocked(fetchRuntimeIdentity).mockResolvedValue({
    ...runtimeIdentityFixture,
    capabilities: ["credentials.v1"],
  });
  vi.mocked(fetchCredentialSigningContext).mockResolvedValue(signingContextFixture());
  daemonHolds([aws]);
});

afterEach(() => {
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
  if (originalCredentials) Object.defineProperty(navigator, "credentials", originalCredentials);
  else Reflect.deleteProperty(navigator, "credentials");
});

describe("SessionCredentialDock", () => {
  it("Should keep each request until it closes, with no way to dismiss it", async () => {
    daemonHolds([aws, database]);
    const { changed, reload } = renderDock();

    expect(await dock()).toHaveTextContent("Waiting for your approval · 2 passwords");
    const names = within(await dock())
      .getAllByRole("button")
      .map(button => button.getAttribute("aria-label") ?? button.textContent);
    expect(names).toEqual(["Hide the requests", "Deny", "Approve", "Review Prod DB"]);

    reload();
    expect(await dock()).toHaveTextContent("2 passwords");

    // Another device approved one of them.
    daemonHolds([aws], [closedCredentialRequest(database)]);
    await changed();
    expect(await result(database)).toHaveTextContent("Approved for one use on Iris's iPhone");
    expect(await dock()).toHaveTextContent("Waiting for your approval · AWS Production");
  });

  it("Should open one request at a time and decide only below its complete command", async () => {
    daemonHolds([aws, database]);
    const { user } = renderDock();
    await approveButton(aws);
    expect(screen.getAllByRole("button", { name: "Approve" })).toHaveLength(1);

    passGuard();
    await user.click(screen.getByRole("button", { name: "Review Prod DB" }));

    const open = await request(database);
    expect(open.getByText("Asked by Reviewer")).toBeInTheDocument();
    const command = open.getByLabelText("Command");
    expect(command).toHaveTextContent("psql -c 'select count(*) from orders'");
    expect(open.getByText("PGHOST=db.example.com")).toBeInTheDocument();
    expect(
      command.compareDocumentPosition(open.getByRole("button", { name: "Approve" })) &
        Node.DOCUMENT_POSITION_FOLLOWING
    ).toBeTruthy();
    expect(screen.getAllByRole("button", { name: "Approve" })).toHaveLength(1);
    expect(
      screen.queryByTestId(`session-credential-request-${aws.request_id}`)
    ).not.toBeInTheDocument();
  });

  it.each([
    {
      name: "the operator when the subject has the operator marker",
      marker: { requested_by: "operator" as const },
      line: "asked by you",
      asker: "Asked by you",
      why: "You clicked Run again for a saved command.",
      agentTexts: 0,
    },
    {
      name: "the agent when the subject has no marker",
      marker: {},
      line: "asked by Reviewer",
      asker: "Asked by Reviewer",
      why: 'The agent says: "Compare the schema with the migration"',
      agentTexts: 1,
    },
    {
      name: "the agent when this version does not know the marker",
      marker: { requested_by: "schedule" as never },
      line: "asked by Reviewer",
      asker: "Asked by Reviewer",
      why: 'The agent says: "Compare the schema with the migration"',
      agentTexts: 1,
    },
  ])("Should name $name", async ({ marker, line, asker, why, agentTexts }) => {
    const other = databaseRequestFixture(marker);
    daemonHolds([aws, other]);
    const { user } = renderDock();
    expect(
      await screen.findByTestId(`session-credential-line-${other.request_id}`)
    ).toHaveTextContent(line);

    // The device key starts the press guard again when it arrives.
    await approveButton(aws);
    passGuard();
    await user.click(screen.getByRole("button", { name: "Review Prod DB" }));

    const open = await request(other);
    expect(open.getByText(asker)).toBeInTheDocument();
    expect(open.getByText(why)).toBeInTheDocument();
    expect(open.queryAllByText(/the agent says/i)).toHaveLength(agentTexts);
  });

  it("Should fold to one line and open again for a new request", async () => {
    const { changed, user } = renderDock();
    await user.click(await screen.findByRole("button", { name: "Hide the requests" }));
    expect(await dock()).toHaveTextContent("Waiting for your approval · AWS Production");
    expect(screen.queryByRole("button", { name: "Approve" })).not.toBeInTheDocument();

    daemonHolds([aws, database]);
    await changed();

    expect(await screen.findByRole("button", { name: "Approve" })).toBeInTheDocument();
  });

  it("Should leave the focus in the composer and ignore a press that comes too early", async () => {
    daemonHolds([]);
    const { changed, user } = renderDock();
    const composer = screen.getByRole("textbox", { name: "Message" });
    await user.type(composer, "Deploy the");

    daemonHolds([aws]);
    await changed();
    const approve = await approveButton(aws);
    expect(composer).toHaveFocus();
    expect(composer).toHaveValue("Deploy the");
    expect(screen.getByText("Waiting for your approval: AWS Production")).toBeInTheDocument();

    await user.click(approve);
    expect(systemCheck).not.toHaveBeenCalled();
    passGuard();
    vi.mocked(approveCredentialRequest).mockResolvedValue(closedCredentialRequest(aws));
    await user.click(approve);
    await waitFor(() => expect(systemCheck).toHaveBeenCalledTimes(1));
  });

  it("Should sign the bytes on the screen and show the result", async () => {
    vi.mocked(approveCredentialRequest).mockImplementation(async () => {
      const closed = closedCredentialRequest(aws);
      daemonHolds([], [closed]);
      return closed;
    });
    const { user } = renderDock();
    const approve = await approveButton(aws);
    passGuard();
    await user.click(approve);

    expect(await result(aws)).toHaveTextContent("Approved for one use");
    const { proof, statement } = sentStatement();
    expect(statement).toMatchObject({
      purpose: "request",
      subject_id: aws.request_id,
      subject_digest: bytesToBase64Url(await sha256(base64UrlToBytes(aws.subject!))),
      key_id: pageKeyFixture().key_id,
      scope: "once",
      seconds: 0,
    });
    expect(challengeOf(systemCheck.mock.calls[0]?.[0])).toBe(
      bytesToBase64Url(await sha256(base64UrlToBytes(proof.webauthn!.statement)))
    );
  });

  it("Should return to Once when the daemon withdraws the chosen time", async () => {
    vi.mocked(approveCredentialRequest).mockResolvedValue(closedCredentialRequest(aws));
    const { changed, user } = renderDock();
    await chooseTime(user, "4 hours");

    // The subject keeps its bytes. Only the choices change.
    daemonHolds([{ ...aws, offered_seconds: [0, 3600] }]);
    await changed();
    await waitFor(async () => expect(await approvalTime()).toHaveTextContent("Once"));
    await user.click(await approvalTime());
    const choices = await screen.findAllByRole("option");
    expect(choices.map(choice => choice.textContent)).toEqual(["Once", "1 hour"]);
    await user.click(screen.getByRole("option", { name: "Once" }));

    // A time that is offered again is a new choice of the person.
    daemonHolds([aws]);
    await changed();
    expect(await approvalTime()).toHaveTextContent("Once");
    const approve = await approveButton(aws);
    passGuard();
    await user.click(approve);
    await waitFor(() => expect(approveCredentialRequest).toHaveBeenCalledTimes(1));
    expect(sentStatement().statement).toMatchObject({ scope: "once", seconds: 0 });
  });

  it("Should read the request again when the daemon rejects the time of an approval", async () => {
    vi.mocked(approveCredentialRequest).mockImplementation(async () => {
      daemonHolds([{ ...aws, offered_seconds: [0] }]);
      throw new CredentialsApiError("Refused", 403, "credential_approval_invalid");
    });
    const { user } = renderDock();
    await chooseTime(user, "4 hours");
    const approve = await approveButton(aws);
    passGuard();
    await user.click(approve);

    expect(await screen.findByRole("alert")).toHaveTextContent(
      "This approval did not match the request."
    );
    await waitFor(async () => expect(await approvalTime()).toHaveTextContent("Once"));
    expect(sentStatement().statement).toMatchObject({ scope: "session", seconds: 14_400 });
    expect(await approveButton(aws)).toBeEnabled();
    expect(approveCredentialRequest).toHaveBeenCalledTimes(1);
  });

  it("Should send nothing when the person closes the system check", async () => {
    systemCheck.mockRejectedValue(Object.assign(new Error("Closed"), { name: "NotAllowedError" }));
    const { user } = renderDock();
    const approve = await approveButton(aws);
    passGuard();
    await user.click(approve);

    await waitFor(() => expect(systemCheck).toHaveBeenCalledTimes(1));
    expect(await approveButton(aws)).toBeEnabled();
    expect(approveCredentialRequest).not.toHaveBeenCalled();
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
  });

  it("Should read the request after a lost answer and send no second proof", async () => {
    vi.mocked(approveCredentialRequest).mockRejectedValue(new TypeError("Failed to fetch"));
    let answer: (request: CredentialRequest) => void = () => {};
    vi.mocked(fetchCredentialRequest).mockReturnValue(
      new Promise(resolve => {
        answer = resolve;
      })
    );
    const { user } = renderDock();
    const approve = await approveButton(aws);
    passGuard();
    await user.click(approve);

    expect(await (await request(aws)).findByText("Checking the result…")).toBeInTheDocument();
    await waitFor(() => expect(fetchCredentialRequest).toHaveBeenCalled());
    daemonHolds([]);
    await act(async () => answer(closedCredentialRequest(aws)));

    expect(await result(aws)).toHaveTextContent("Approved for one use");
    expect(approveCredentialRequest).toHaveBeenCalledTimes(1);
    expect(systemCheck).toHaveBeenCalledTimes(1);
  });

  it("Should deny without a system check", async () => {
    vi.mocked(denyCredentialRequest).mockImplementation(async () => {
      daemonHolds([]);
      return closedCredentialRequest(aws, {
        status: "denied",
        grant: null,
        decided_by: { kind: "operator", key_id: "", device_id: "local", name: "" },
      });
    });
    const { user } = renderDock();
    const open = await request(aws);
    // The key of this device arrives after the request and starts the guard again.
    await approveButton(aws);
    passGuard();
    await user.click(open.getByRole("button", { name: "Deny" }));

    expect(await result(aws)).toHaveTextContent("Denied on the computer");
    expect(systemCheck).not.toHaveBeenCalled();
  });

  it("Should show how a request ended while the page did not follow it", async () => {
    const { changed } = renderDock();
    await request(aws);

    // More than a minute later, neither list has the request.
    vi.mocked(fetchCredentialRequest).mockResolvedValue(
      closedCredentialRequest(aws, { status: "expired", decided_by: null, grant: null })
    );
    daemonHolds([]);
    await changed();

    expect(await result(aws)).toHaveTextContent("Expired");
    expect(fetchCredentialRequest).toHaveBeenCalledWith("local", aws.request_id, expect.anything());
  });

  it("Should offer the setup and keep Deny on a device that can't approve", async () => {
    vi.mocked(fetchCredentialSigningContext).mockResolvedValue(
      signingContextFixture({ this_device: [] })
    );
    renderDock();
    const open = await request(aws);

    expect(await open.findByRole("button", { name: "Set up" })).toBeEnabled();
    expect(open.getByText("This device can't approve yet.")).toBeInTheDocument();
    expect(open.getByRole("button", { name: "Deny" })).toBeEnabled();
    expect(open.queryByRole("button", { name: "Approve" })).not.toBeInTheDocument();
  });

  it("Should offer only Deny for a request from a newer version", async () => {
    const newer = credentialRequestFixture({ request_id: "crq_new" }, { v: 2 as never });
    daemonHolds([newer]);
    renderDock();
    const open = await request(newer);

    expect(open.getByText("Update CompozyOS to answer this request.")).toBeInTheDocument();
    expect(open.getAllByRole("button").map(button => button.textContent)).toEqual(["Deny"]);
  });

  it("Should show the request without a decision in a view that can only read", async () => {
    renderDock({ canAnswer: false });
    const open = await request(aws);

    expect(open.getByText("./scripts/aws-login.sh")).toBeInTheDocument();
    expect(open.queryAllByRole("button")).toEqual([]);
  });

  it("Should show and read nothing on a computer without the feature", async () => {
    vi.mocked(fetchRuntimeIdentity).mockResolvedValue(runtimeIdentityFixture);
    const { changed } = renderDock();
    await waitFor(() => expect(fetchRuntimeIdentity).toHaveBeenCalled());
    await changed();

    expect(screen.queryByTestId("session-credential-dock")).not.toBeInTheDocument();
    expect(fetchSessionCredentialRequests).not.toHaveBeenCalled();
  });
});

describe("SessionCredentialDockView", () => {
  it("Should let the result line leave after eight seconds", () => {
    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout"] });
    try {
      const onLeave = vi.fn();
      const item = settledCredentialItem();
      render(
        <SessionCredentialDockView
          canAnswer
          device={{ context: undefined, key: null, offer: null }}
          items={[item]}
          offline={false}
          onApprove={vi.fn()}
          onDeny={vi.fn()}
          onLeave={onLeave}
          onSetUp={vi.fn()}
          sessionId={CREDENTIAL_SESSION_ID}
        />
      );

      act(() => {
        vi.advanceTimersByTime(7_999);
      });
      expect(onLeave).not.toHaveBeenCalled();
      act(() => {
        vi.advanceTimersByTime(1);
      });
      expect(onLeave).toHaveBeenCalledWith(item.request.request_id);
    } finally {
      vi.useRealTimers();
    }
  });
});
