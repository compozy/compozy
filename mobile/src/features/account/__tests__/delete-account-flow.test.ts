import type { DeleteAccountOutcome, ReauthCodeOutcome, ReauthOutcome } from "@/data/account";
import type { AuthProvider, BiometricResult } from "@/data/types";

import { DeleteAccountFlow } from "../delete-account-flow";
import { problemText } from "../delete-account-state";

const EMAIL = "maya@studio.dev";

function createFlow(provider: AuthProvider = "google") {
  const calls: string[] = [];
  const deps = {
    account: {
      reauthenticate: jest.fn(async (): Promise<ReauthOutcome> => ({ kind: "fresh" })),
      submitReauthCode: jest.fn(async (): Promise<ReauthCodeOutcome> => ({ kind: "fresh" })),
      deleteAccount: jest.fn(async (): Promise<DeleteAccountOutcome> => {
        calls.push("delete");
        return { kind: "deleting", storeSubscription: null };
      }),
    },
    biometrics: {
      authenticate: jest.fn(async (): Promise<BiometricResult> => {
        calls.push("verify");
        return "success";
      }),
    },
    email: EMAIL,
    provider,
    onDeleted: jest.fn(),
  };
  const flow = new DeleteAccountFlow(deps);
  const close = flow.subscribe(() => undefined);
  return { flow, deps, calls, close };
}

describe("delete account", () => {
  // The flow has no input for the app-lock setting, so the check also runs with app lock off.
  it("Should check the screen lock right before the delete call (UT-054)", async () => {
    const { flow, deps, calls } = createFlow();
    await flow.reauthenticate();
    expect(flow.getSnapshot()).toEqual({
      step: "email",
      busy: null,
      error: null,
      notice: null,
    });
    expect(calls).toEqual([]);

    await flow.confirm(` ${EMAIL.toUpperCase()} `);
    expect(calls).toEqual(["verify", "delete"]);
    expect(deps.biometrics.authenticate).toHaveBeenCalledWith(expect.any(String), {
      allowPasscode: true,
    });
    expect(deps.onDeleted).toHaveBeenCalledWith(null);
  });

  it.each(["cancelled", "failed", "unavailable", "passcode_required"] as const)(
    "Should not call the server when the check returns %s (UT-054)",
    async result => {
      const { flow, deps } = createFlow();
      deps.biometrics.authenticate.mockResolvedValue(result);
      await flow.reauthenticate();
      await flow.confirm(EMAIL);
      expect(deps.account.deleteAccount).not.toHaveBeenCalled();
      // The email is right, so its field shows no error.
      expect(flow.getSnapshot()).toMatchObject({ step: "email", busy: null, error: null });
    }
  );

  it("Should not reach the delete step without a fresh sign-in", async () => {
    const { flow, deps } = createFlow();
    deps.account.reauthenticate.mockResolvedValue({ kind: "error", error: "account_mismatch" });
    await flow.reauthenticate();
    expect(flow.getSnapshot()).toEqual({
      step: "intro",
      busy: null,
      error: "account_mismatch",
    });
    await flow.confirm(EMAIL);
    expect(deps.biometrics.authenticate).not.toHaveBeenCalled();
    expect(deps.account.deleteAccount).not.toHaveBeenCalled();
  });

  it("Should ask a GitHub account for the email code", async () => {
    const { flow, deps } = createFlow("github");
    deps.account.reauthenticate.mockResolvedValue({
      kind: "email_code",
      sentTo: "m•••@studio.dev",
    });
    deps.account.submitReauthCode.mockResolvedValueOnce({ kind: "error", error: "invalid_code" });
    await flow.reauthenticate();
    await flow.submitCode("000000");
    expect(flow.getSnapshot()).toMatchObject({
      step: "code",
      error: "invalid_code",
      notice: null,
    });
    await flow.submitCode("123456");
    expect(flow.getSnapshot()).toMatchObject({ step: "email" });
  });

  it("Should refuse another email before the check and before the call", async () => {
    const { flow, calls } = createFlow();
    await flow.reauthenticate();
    await flow.confirm("other@studio.dev");
    expect(flow.getSnapshot()).toEqual({
      step: "email",
      busy: null,
      error: "email_mismatch",
      notice: null,
    });
    expect(calls).toEqual([]);
  });

  it("Should start again when the server says that the sign-in is too old", async () => {
    const { flow, deps } = createFlow();
    deps.account.deleteAccount.mockResolvedValue({ kind: "error", error: "not_fresh" });
    await flow.reauthenticate();
    await flow.confirm(EMAIL);
    expect(flow.getSnapshot()).toEqual({ step: "intro", busy: null, error: "sign_in_expired" });
    expect(deps.onDeleted).not.toHaveBeenCalled();
  });

  it("Should name the problem in the language of the app", () => {
    expect(problemText("sign_in_not_confirmed", "github", "en")).toBe(
      "GitHub did not confirm a new sign-in. Try again."
    );
    expect(problemText("sign_in_not_confirmed", "github", "pt-BR")).toBe(
      "Não recebemos a confirmação de um novo acesso com GitHub. Tente de novo."
    );
  });

  it("Should not delete when the user leaves during the screen-lock check", async () => {
    const { flow, deps, close } = createFlow();
    await flow.reauthenticate();
    deps.biometrics.authenticate.mockImplementation(async () => {
      close();
      return "success";
    });
    await flow.confirm(EMAIL);
    expect(deps.account.deleteAccount).not.toHaveBeenCalled();
  });
});
