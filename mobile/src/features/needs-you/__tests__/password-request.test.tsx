import { act, fireEvent, render, screen } from "@testing-library/react-native";
import { decodeBase64Url } from "compozy-bridge/src/approval-key";
import type { ReactElement } from "react";
import { Alert } from "react-native";

import PasswordApprovalsRoute from "@/app/(tabs)/settings/password-approvals";
import { ComputerApiError } from "@/data/api-error";
import type { CredentialComputer, CredentialRequest, CredentialsApi } from "@/data/credentials";
import {
  createFixtureCredentials,
  credentialGrant,
  credentialRequest,
  fixtureApprovingPhone,
  fixtureCredentialComputer,
  fixtureOperator,
  fixturePhoneDenial,
  promptRequest,
  type FixtureCredentialsOptions,
} from "@/data/fixture-credentials";
import { FIXTURE_NOW, fixtureSession } from "@/data/fixtures";
import { CredentialStore } from "@/features/credentials/credential-store";
import {
  CredentialStoreProvider,
  usePasswordActions,
  usePasswordRequest,
  useSessionPasswords,
} from "@/features/credentials/credentials-context";
import { PasswordRow } from "@/features/credentials/password-row";
import { PasswordScreen } from "@/features/credentials/password-screen";
import { PasswordSheet } from "@/features/credentials/password-sheet";
import { usePasswordCards } from "@/features/credentials/use-queue-cards";
import {
  createComputerCredentialsApi,
  type ComputerCredentialsDeps,
} from "@/platform/credentials/computer-credentials";

import { NeedsYouList } from "../needs-you-list";
import { MOVED_CARDS_GUARD_MS } from "../needs-you-store";
import { storyList } from "../story-entries";

jest.mock("expo-router", () => {
  const { useEffect } = jest.requireActual<typeof import("react")>("react");
  return {
    useFocusEffect: (effect: () => void | (() => void)) => useEffect(effect, [effect]),
  };
});

// The scroll view follows the keyboard with native code.
jest.mock("react-native-keyboard-controller", () => ({
  KeyboardAwareScrollView:
    jest.requireActual<typeof import("react-native")>("react-native").ScrollView,
}));

const at = FIXTURE_NOW.getTime();
const COMPUTER = fixtureCredentialComputer;
const SESSION = { computerId: COMPUTER.id, workspaceId: "ws_infra", sessionId: "sess_deploy" };
const aws = credentialRequest("aws", {}, { at });
/** A subagent of the same session asks later. */
const sudo = promptRequest(at + 60_000);

beforeEach(() => jest.useFakeTimers({ now: at + 120_000 }));
afterEach(() => jest.useRealTimers());

/** Failures of a decision that was sent. */
const LOST = { status: 0, code: "timeout" };
const CANCELED = { status: 0, code: "approval_cancelled" };
const RESOLVED = { status: 409, code: "credential_already_resolved" };

const wait = (ms: number) => act(async () => void (await jest.advanceTimersByTimeAsync(ms)));
/** The buttons of a card ignore the first moment after the card appears or moves. */
const passGuard = () => wait(MOVED_CARDS_GUARD_MS);
/**
 * The `deniedBy` of the fixture denies the request, and this phone sends nothing. The timers of the
 * fixture must run before the call can end.
 */
const denyElsewhere = (api: CredentialsApi, requestId: string) =>
  act(async () => {
    const denied = api.deny(COMPUTER.id, requestId);
    await jest.advanceTimersByTimeAsync(10);
    await denied;
  });
const button = (name: string) => screen.getByRole("button", { name });
const press = async (name: string) => {
  await fireEvent.press(button(name));
  await wait(10);
};

/** One computer with approvals in memory, and the calls that leave the phone. */
async function renderWith(
  tree: ReactElement,
  options: FixtureCredentialsOptions,
  patch: Partial<CredentialsApi> = {}
) {
  const api = { ...createFixtureCredentials({ latencyMs: 0, ...options }), ...patch };
  const sign = jest.spyOn(api, "sign");
  const approve = jest.spyOn(api, "approve");
  const store = new CredentialStore(api, fixtureSession.deviceId);
  await render(
    <CredentialStoreProvider store={store} api={api} whileChecking={work => work()}>
      {tree}
    </CredentialStoreProvider>
  );
  await wait(10);
  return { api, sign, approve };
}

function Queue() {
  const extra = usePasswordCards({ onSetUp: () => undefined, onOpenSession: () => undefined });
  return <NeedsYouList state={storyList([])} extra={extra} />;
}

const renderQueue = (request: CredentialRequest, patch?: Partial<CredentialsApi>) =>
  renderWith(<Queue />, { requests: [request] }, patch);

const passwordOf = (item: string, variable: string) => ({
  vault_id: "vlt_agents",
  item_id: `itm_${variable}`,
  section_id: "",
  field_id: "password",
  vault: "Agents",
  item,
  label: "password",
  kind: "concealed",
  bind: { env: variable },
});

/** Format characters, the two separators, a tab, and the controls after the ASCII pictures. */
const HIDDEN_CHARACTERS = "\u0600\u00ad\u200b\ufeff\u{e0061}\u2028\u2029\t\u007f\u0085";
const COMMAND =
  "./migrate.sh --note 'two words' 'safe<U+202E>fdp.exe␇' " +
  "'<U+0600><U+00AD><U+200B><U+FEFF><U+E0061><U+2028><U+2029>␉<U+007F><U+0085>'";

/** The text continues past the edge of the screen, and nothing shows that. */
function scrollsSideways(text: string): boolean {
  let element = screen.getByText(text).parent;
  while (element && !element.props.horizontal) element = element.parent;
  return element !== null;
}

describe("UT-010: the password request card", () => {
  it("Should show every part of the signed command, and no part that a character can hide", async () => {
    const request = credentialRequest(
      "databases",
      {
        profile: { id: "prf_work", name: "work" },
        fields: [passwordOf("Orders", "PGPASSWORD"), passwordOf("Cache", "REDIS_PASSWORD")],
        use: {
          kind: "command",
          command: "./migrate.sh",
          args: ["--note", "two words", "safe\u202efdp.exe\u0007", HIDDEN_CHARACTERS],
          cwd: "/srv/api",
          env: { PGHOST: "db.internal", MODE: "a\nb" },
          visible: false,
        },
        purpose: "Move the orders",
        asked_seconds: 14_400,
      },
      { at }
    );
    await renderQueue(request);

    for (const text of [
      "Deploy the API",
      `claude-code · infra · ${COMPUTER.name} · work`,
      "Use 2 items?",
      "Orders · Agents",
      "Cache · Agents",
      "to PGPASSWORD",
      "to REDIS_PASSWORD",
      COMMAND,
      "PGHOST=db.internal\nMODE=a␊\nb",
      `in /srv/api on ${COMPUTER.name}`,
      "“Move the orders”",
      "Asked for 4 hours.",
      "Expires in 23 h",
    ]) {
      expect(screen.getByText(text)).toBeOnTheScreen();
    }
    expect(scrollsSideways(COMMAND)).toBe(false);
    expect(scrollsSideways("PGHOST=db.internal\nMODE=a␊\nb")).toBe(false);
    // Two items with the same label stay apart, also for a screen reader.
    expect(screen.getAllByText("password")).toHaveLength(2);
    expect(
      screen.getByLabelText(
        "Use 2 items?. Orders, Agents. password to PGPASSWORD. " +
          "Cache, Agents. password to REDIS_PASSWORD. Once"
      )
    ).toBeOnTheScreen();
  });

  it("Should say that the operator asked only for the operator marker", async () => {
    const sentence = "You clicked Run again for a saved command.";
    const marked = credentialRequest("marked", { requested_by: "operator" }, { at });
    await renderQueue(marked);
    expect(screen.getByText(sentence)).toBeOnTheScreen();
    expect(screen.queryByText("The agent says")).toBeNull();
    expect(screen.queryByText("“Log in to AWS for the deploy”")).toBeNull();
    // The agent still names the session that gets the value.
    expect(screen.getByText(/^claude-code · infra/)).toBeOnTheScreen();
    await screen.unmount();

    for (const ordinary of [
      aws,
      credentialRequest("newer", { requested_by: "schedule" }, { at }),
    ]) {
      await renderQueue(ordinary);
      expect(screen.getByText("The agent says")).toBeOnTheScreen();
      expect(screen.getByText("“Log in to AWS for the deploy”")).toBeOnTheScreen();
      expect(screen.queryByText(sentence)).toBeNull();
      await screen.unmount();
    }
  });

  it("Should show a hidden prompt without a command", async () => {
    await renderQueue(sudo);
    for (const text of [
      "Use Studio login?",
      "to the prompt",
      "Answers the prompt of sudo",
      "[sudo] password for maya:",
      `in terminal term-0123456789ab on ${COMPUTER.name}`,
    ]) {
      expect(screen.getByText(text)).toBeOnTheScreen();
    }
    expect(screen.queryByText("Runs")).toBeNull();
    expect(scrollsSideways("[sudo] password for maya:")).toBe(false);
  });

  it("Should sign the bytes that it shows, for one use, and only after the first moment", async () => {
    const { sign, approve } = await renderQueue(aws);
    expect(screen.getByRole("radio", { name: "Once" })).toBeChecked();
    await fireEvent.press(button("Approve"));
    expect(sign).not.toHaveBeenCalled();

    await passGuard();
    await press("Approve");
    expect(sign.mock.calls.map(([, input]) => input)).toEqual([
      {
        purpose: "request",
        subjectId: aws.request_id,
        subject: decodeBase64Url(aws.subject ?? ""),
        scope: "once",
        seconds: 0,
      },
    ]);
    expect(approve.mock.calls).toEqual([[COMPUTER.id, aws.request_id, "fixture-proof"]]);
    expect(screen.getByText("Approved for one use")).toBeOnTheScreen();

    await press("Revoke the access to AWS Production");
    expect(screen.getByText("Access ended")).toBeOnTheScreen();
  });

  it("Should sign the time that the person selects, and say what it allows", async () => {
    const { sign } = await renderQueue(aws);
    await fireEvent.press(screen.getByRole("radio", { name: "4 hours" }));
    expect(
      screen.getByText(
        /^Any command or hidden prompt in this session can use these fields until \d+:\d\d\s[AP]M\.$/
      )
    ).toBeOnTheScreen();
    await passGuard();
    await press("Approve");
    expect(sign.mock.calls[0]?.[1]).toMatchObject({ scope: "session", seconds: 14_400 });
    expect(screen.getByText(/^Approved until \d+:\d\d\s[AP]M$/)).toBeOnTheScreen();
  });

  it("Should select one use when the computer stops offering the selected time", async () => {
    let offered = aws.offered_seconds;
    let changed: (computerId: string) => void = () => undefined;
    const { sign } = await renderQueue(aws, {
      watch: onChange => {
        changed = onChange;
        return () => undefined;
      },
      requests: async () => ({ requests: [{ ...aws, offered_seconds: offered }], recent: [] }),
    });
    await passGuard();
    await fireEvent.press(screen.getByRole("radio", { name: "4 hours" }));
    expect(screen.getByRole("radio", { name: "4 hours" })).toBeChecked();

    offered = [];
    await act(async () => changed(COMPUTER.id));
    await wait(10);
    expect(screen.getAllByRole("radio")).toHaveLength(1);
    expect(screen.getByRole("radio", { name: "Once" })).toBeChecked();
    await passGuard();
    await press("Approve");
    expect(sign.mock.calls[0]?.[1]).toMatchObject({ scope: "once", seconds: 0 });
  });

  it.each([
    ["cancels the check", () => Promise.reject(new ComputerApiError(CANCELED))],
    ["completes the check", () => Promise.resolve("late-proof")],
  ])("Should keep the decision of the computer when the person then %s", async (_case, outcome) => {
    let close: (answer: Promise<string>) => void = () => undefined;
    const { api, approve } = await renderWith(
      <Queue />,
      { requests: [aws], deniedBy: fixtureOperator },
      { sign: () => new Promise<string>(resolve => (close = resolve)) }
    );
    await passGuard();
    await press("Approve");
    await denyElsewhere(api, aws.request_id);
    expect(screen.getByText("Denied on the computer")).toBeOnTheScreen();

    await act(async () => close(outcome()));
    await wait(10);
    expect(screen.getByText("Denied on the computer")).toBeOnTheScreen();
    expect(screen.queryByRole("button", { name: "Approve" })).toBeNull();
    expect(approve).not.toHaveBeenCalled();
  });

  it("Should read the request after a canceled check that hid its last change", async () => {
    await renderQueue(aws, {
      sign: async () => {
        throw new ComputerApiError(CANCELED);
      },
      request: async () => ({ ...aws, status: "denied", decided_by: fixtureOperator }),
    });
    await passGuard();
    await press("Approve");
    expect(screen.getByText("Denied on the computer")).toBeOnTheScreen();
  });

  it("Should send nothing when the person cancels the check", async () => {
    const { approve } = await renderQueue(aws, {
      sign: async () => {
        throw new ComputerApiError(CANCELED);
      },
    });
    await passGuard();
    await press("Approve");
    expect(approve).not.toHaveBeenCalled();
    expect(button("Approve")).toBeEnabled();
    expect(screen.queryByText(/Nothing was approved/)).toBeNull();
  });

  it("Should read the result of a lost answer and never send the approval again", async () => {
    let online = false;
    let changed: (computerId: string) => void = () => undefined;
    const lost = new ComputerApiError({ status: 0, code: "timeout" });
    const { approve } = await renderQueue(aws, {
      watch: onChange => {
        changed = onChange;
        return () => undefined;
      },
      approve: async () => {
        throw lost;
      },
      request: async () => {
        if (!online) throw lost;
        return { ...aws, status: "expired" };
      },
    });
    await passGuard();
    await press("Approve");
    expect(screen.getByText("Checking the result…")).toBeOnTheScreen();
    expect(screen.queryByRole("button", { name: "Approve" })).toBeNull();

    online = true;
    await act(async () => changed(COMPUTER.id));
    await wait(10);
    expect(screen.getByText("Expired")).toBeOnTheScreen();
    expect(approve).toHaveBeenCalledTimes(1);
  });

  it("Should read a lost result again when no change comes", async () => {
    let reads = 0;
    let online = false;
    await renderQueue(aws, {
      watch: () => () => undefined,
      deny: async () => {
        throw new ComputerApiError(LOST);
      },
      request: async () => {
        reads += 1;
        if (!online) throw new ComputerApiError(LOST);
        return aws;
      },
    });
    await passGuard();
    await press("Deny");
    await wait(6_000);
    expect(screen.getByText("Checking the result…")).toBeOnTheScreen();
    expect(reads).toBe(3);

    online = true;
    await wait(3_000);
    expect(button("Deny")).toBeEnabled();
    await wait(6_000);
    expect(reads).toBe(4);
  });

  it("Should show a request after a failed read when no change comes", async () => {
    let online = false;
    let reads = 0;
    await renderQueue(aws, {
      watch: () => () => undefined,
      requests: async () => {
        reads += 1;
        if (!online) throw new ComputerApiError(LOST);
        return { requests: [aws], recent: [] };
      },
    });
    await wait(3_000);
    expect(screen.queryByText("Use AWS Production?")).toBeNull();

    online = true;
    await wait(3_000);
    expect(screen.getByText("Use AWS Production?")).toBeOnTheScreen();
    const answered = reads;
    await wait(9_000);
    expect(reads).toBe(answered);
  });

  it("Should not open the card again for a read from before the decision", async () => {
    const lost = async () => {
      throw new ComputerApiError(LOST);
    };
    let changed: (computerId: string) => void = () => undefined;
    let finish: () => void = () => undefined;
    let read = () => new Promise<CredentialRequest>(resolve => (finish = () => resolve(aws)));
    await renderQueue(aws, {
      watch: onChange => {
        changed = onChange;
        return () => undefined;
      },
      sign: async () => {
        throw new ComputerApiError(CANCELED);
      },
      deny: lost,
      request: () => read(),
    });
    await passGuard();
    // The canceled check starts a read, and its answer comes after the denial.
    await press("Approve");
    read = lost;
    await passGuard();
    await press("Deny");
    await act(async () => finish());
    await wait(10);
    expect(screen.getByText("Checking the result…")).toBeOnTheScreen();
    expect(screen.queryByRole("button", { name: "Deny" })).toBeNull();

    read = async () => aws;
    await act(async () => changed(COMPUTER.id));
    await wait(10);
    expect(button("Deny")).toBeEnabled();
  });

  it.each([
    ["the answer of its denial got lost", LOST, fixturePhoneDenial, "Denied"],
    ["its denial arrived before", RESOLVED, fixturePhoneDenial, "Denied"],
    ["the computer denied first", RESOLVED, fixtureOperator, "Denied on the computer"],
    [
      "another device denied and the answer got lost",
      LOST,
      { ...fixturePhoneDenial, device_id: "dev_ipad", name: "Maya's iPad" },
      "Denied on Maya's iPad",
    ],
  ])("Should say who denied when %s", async (_case, failure, decided_by, result) => {
    await renderQueue(aws, {
      deny: async () => {
        throw new ComputerApiError(failure);
      },
      request: async () => ({ ...aws, status: "denied", decided_by }),
    });
    await passGuard();
    await press("Deny");
    expect(screen.getByText(result)).toBeOnTheScreen();
  });

  it("Should not report a failure when the access ended before the revoke", async () => {
    const call = async () => {
      throw new ComputerApiError({ status: 404, code: "credential_not_found" });
    };
    const { revoke } = createComputerCredentialsApi({
      calls: { call },
    } as unknown as ComputerCredentialsDeps);
    const used = { ...credentialGrant(aws, "once", { at }), state: "used", uses: 1 };
    const alert = jest.spyOn(Alert, "alert").mockImplementation(() => undefined);
    await renderQueue(aws, {
      revoke,
      request: async () => ({ ...aws, status: "approved", grant: used }),
    });
    await passGuard();
    await press("Approve");
    await press("Revoke the access to AWS Production");
    expect(alert).not.toHaveBeenCalled();
    expect(screen.getByText("Approved for one use")).toBeOnTheScreen();
    expect(screen.queryByRole("button", { name: /^Revoke/ })).toBeNull();
    alert.mockRestore();
  });

  it("Should offer only Deny for a request of a newer version", async () => {
    const newer = credentialRequest("newer", { v: 2 }, { at });
    await renderQueue(newer);
    expect(screen.getByText("Update CompozyOS to answer this request.")).toBeOnTheScreen();
    expect(screen.queryByRole("button", { name: "Approve" })).toBeNull();
    expect(button("Deny")).toBeEnabled();
  });

  it("Should offer the setup and Deny on a phone that cannot approve", async () => {
    const phone = { ...fixtureApprovingPhone, key: "missing" as const };
    await renderWith(<Queue />, { requests: [aws], phone });
    expect(screen.getByText("This phone can't approve yet.")).toBeOnTheScreen();
    expect(button("Set up")).toBeEnabled();
    expect(screen.queryByRole("button", { name: "Approve" })).toBeNull();
    expect(button("Deny")).toBeEnabled();
  });
});

describe("UT-010: the password request of a notification", () => {
  function Detail() {
    const { lookup, retry } = usePasswordRequest(COMPUTER.id, aws.request_id);
    return <PasswordScreen lookup={lookup} onRetry={retry} />;
  }

  it("Should say that an open request left, and offer no decision for it", async () => {
    let requests = [aws];
    let changed: (computerId: string) => void = () => undefined;
    await renderWith(
      <Detail />,
      {},
      {
        watch: onChange => {
          changed = onChange;
          return () => undefined;
        },
        requests: async () => ({ requests, recent: [] }),
        request: async () => {
          const [request] = requests;
          if (!request) throw new ComputerApiError({ status: 404, code: "credential_not_found" });
          return request;
        },
      }
    );
    expect(button("Deny")).toBeOnTheScreen();

    requests = [];
    await act(async () => changed(COMPUTER.id));
    await wait(10);
    expect(screen.getByText("This request is no longer open.")).toBeOnTheScreen();
    expect(screen.queryByRole("button", { name: "Deny" })).toBeNull();
  });
});

describe("UT-010: the password requests of a session", () => {
  function SessionSheet() {
    const requests = useSessionPasswords(SESSION);
    const { approve, deny } = usePasswordActions();
    if (requests.length === 0) return null;
    return (
      <PasswordSheet
        requests={requests}
        phone={fixtureApprovingPhone}
        onApprove={(entry, scope) => void approve(entry, scope)}
        onDeny={entry => void deny(entry)}
      />
    );
  }

  it("Should list the requests with the ones of subagents, and return to the list after each", async () => {
    await renderWith(<SessionSheet />, { requests: [sudo, aws] });
    const rows = () => screen.getAllByRole("button").map(row => row.props.accessibilityLabel);
    expect(rows()).toEqual([
      "Use AWS Production?, claude-code · Expires in 23 h",
      "Use Studio login?, reviewer · Expires in 23 h",
    ]);

    await passGuard();
    await press("Use Studio login?, reviewer · Expires in 23 h");
    expect(screen.getByText("Answers the prompt of sudo")).toBeOnTheScreen();
    await press("Back");
    expect(rows()).toHaveLength(2);

    await passGuard();
    await press("Use Studio login?, reviewer · Expires in 23 h");
    await passGuard();
    await press("Deny");
    expect(screen.getByText("Denied")).toBeOnTheScreen();
    expect(rows()).toEqual(["Use AWS Production?, claude-code · Expires in 23 h"]);
  });

  it("Should keep the row until each request closes, and then show the result for 8 seconds", async () => {
    const onReview = jest.fn();
    const { api } = await renderWith(<PasswordRow session={SESSION} onReview={onReview} />, {
      requests: [aws, sudo],
      deniedBy: fixtureOperator,
    });
    expect(screen.getByText("2 passwords wait for you")).toBeOnTheScreen();
    await passGuard();
    await press("Review");
    expect(onReview).toHaveBeenCalledTimes(1);

    await denyElsewhere(api, sudo.request_id);
    expect(screen.getByText("Use AWS Production?")).toBeOnTheScreen();
    await denyElsewhere(api, aws.request_id);
    expect(screen.queryByRole("button", { name: "Review" })).toBeNull();
    expect(screen.getByText("Denied on the computer")).toBeOnTheScreen();
    await wait(8_000);
    expect(screen.queryByText("Denied on the computer")).toBeNull();
  });
});

describe("UT-010: the access on a computer that is offline", () => {
  it("Should say that the access is unknown and not that nothing is open", async () => {
    await renderWith(
      <PasswordApprovalsRoute />,
      {},
      { computers: () => [{ ...COMPUTER, online: false }] }
    );
    expect(screen.getByText(`Can't read the access on ${COMPUTER.name}.`)).toBeOnTheScreen();
    expect(screen.queryByText("Nothing is open now.")).toBeNull();
  });
});

describe("UT-010: a computer with an older version", () => {
  it("Should have one disabled row and no read until it returns with the update", async () => {
    let computers: CredentialComputer[] = [{ ...COMPUTER, supported: false }];
    let changed: (computerId: string) => void = () => undefined;
    const { api } = await renderWith(
      <>
        <PasswordApprovalsRoute />
        <PasswordRow session={SESSION} onReview={() => undefined} />
      </>,
      { requests: [aws], phone: { ...fixtureApprovingPhone, key: "missing" } },
      {
        computers: () => computers,
        watch: onChange => {
          changed = onChange;
          return () => undefined;
        },
        ...failingReads(),
      }
    );
    const toggle = () =>
      screen.getByRole("switch", { name: `Approve passwords of ${COMPUTER.name} on this phone` });
    expect(screen.getByText(`Update CompozyOS on ${COMPUTER.name}`)).toBeOnTheScreen();
    expect(toggle()).toBeDisabled();
    expect(screen.queryByText("Active access")).toBeNull();
    expect(screen.queryByText("Use AWS Production?")).toBeNull();
    for (const read of READS) expect(api[read]).not.toHaveBeenCalled();

    Object.assign(
      api,
      createFixtureCredentials({
        latencyMs: 0,
        requests: [aws],
        phone: { ...fixtureApprovingPhone, key: "missing" },
      }),
      { computers: () => computers }
    );
    computers = [COMPUTER];
    await act(async () => changed(COMPUTER.id));
    await wait(10);
    expect(screen.getByText("Use AWS Production?")).toBeOnTheScreen();
    expect(screen.getByText("Nothing is open now.")).toBeOnTheScreen();
    expect(toggle()).toBeEnabled();

    await fireEvent(toggle(), "valueChange", true);
    await wait(10);
    expect(screen.getByText("K7QM 2XRT 9BHD")).toBeOnTheScreen();
    expect(
      screen.getByText("Confirm this code on a device that already approves.")
    ).toBeOnTheScreen();
  });

  it("Should drop the requests of a computer that returns with an older version", async () => {
    let computers: CredentialComputer[] = [COMPUTER];
    let changed: (computerId: string) => void = () => undefined;
    let answer = Promise.resolve({ requests: [aws], recent: [] });
    await renderWith(
      <Queue />,
      {},
      {
        computers: () => computers,
        watch: onChange => {
          changed = onChange;
          return () => undefined;
        },
        requests: () => answer,
      }
    );
    const report = async (computer: CredentialComputer) => {
      computers = [computer];
      await act(async () => changed(COMPUTER.id));
      await wait(10);
    };
    await report({ ...COMPUTER, online: false });
    expect(screen.getByText("Use AWS Production?")).toBeOnTheScreen();

    // A read starts before the update leaves, and its answer comes after.
    let finish: () => void = () => undefined;
    const last = answer;
    answer = new Promise(resolve => (finish = () => resolve(last)));
    await report(COMPUTER);
    await report({ ...COMPUTER, supported: false });
    expect(screen.queryByText("Use AWS Production?")).toBeNull();
    await act(async () => finish());
    await wait(10);
    expect(screen.queryByText("Use AWS Production?")).toBeNull();

    answer = last;
    await report(COMPUTER);
    expect(screen.getByText("Use AWS Production?")).toBeOnTheScreen();
  });
});

const READS = ["requests", "phone", "grants", "pendingDevices"] as const;

/** An older computer has none of these routes. */
function failingReads(): Pick<CredentialsApi, (typeof READS)[number]> {
  const missing = () =>
    jest.fn(async () => {
      throw new ComputerApiError({ status: 404 });
    });
  return { requests: missing(), phone: missing(), grants: missing(), pendingDevices: missing() };
}
