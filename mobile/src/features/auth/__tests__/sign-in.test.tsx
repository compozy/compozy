import { LocaleProvider } from "@compozy/i18n/react";
import { fireEvent, render, screen } from "@testing-library/react-native";

import { DataSourceProvider } from "@/data/data-source-context";
import { createFixtureDataSource } from "@/data/fixture-data-source";
import type { SignInOutcome } from "@/data/types";

import { SessionProvider, type SessionState } from "../session-context";
import { SignInView } from "../sign-in-view";
import { initialSignInState, signInMessage, signInReducer } from "../sign-in-state";
import { useSignIn } from "../use-sign-in";

const SIGNED_OUT: SessionState = { status: "signed_out" };
const OFFLINE_TEXT = "Can't reach CompozyOS.";
const noop = () => undefined;

function SignInRoute() {
  const { state, start, retry } = useSignIn();
  return (
    <SignInView
      state={state}
      onLanguage={noop}
      onProvider={provider => void start(provider)}
      onRetry={retry}
    />
  );
}

/** Runs the real sign-in flow. Only the provider and the network are replaced. */
async function renderSignIn(...outcomes: SignInOutcome[]) {
  const signIn = jest.fn(
    async (): Promise<SignInOutcome> => outcomes.shift() ?? { kind: "cancelled" }
  );
  const fixtures = createFixtureDataSource();
  await render(
    <DataSourceProvider value={{ ...fixtures, auth: { ...fixtures.auth, signIn } }}>
      <SessionProvider initial={SIGNED_OUT}>
        <SignInRoute />
      </SessionProvider>
    </DataSourceProvider>
  );
  return signIn;
}

describe("sign-in", () => {
  it("Should return to idle with no error when the user cancels the provider sheet (UT-040)", async () => {
    const signIn = await renderSignIn({ kind: "cancelled" });

    await fireEvent.press(screen.getByRole("button", { name: "Continue with Google" }));

    expect(signIn).toHaveBeenCalledTimes(1);
    expect(screen.queryByRole("alert")).toBeNull();
    expect(screen.getByRole("button", { name: "Continue with Google" })).toBeEnabled();
  });

  it("Should show the offline message and retry with the same provider (UT-041)", async () => {
    const signIn = await renderSignIn(
      { kind: "error", error: "offline" },
      { kind: "error", error: "offline" }
    );

    await fireEvent.press(screen.getByRole("button", { name: "Continue with GitHub" }));
    expect(await screen.findByText(OFFLINE_TEXT)).toBeOnTheScreen();

    await fireEvent.press(screen.getByRole("button", { name: "Try again" }));
    expect(signIn).toHaveBeenCalledTimes(2);
    expect(signIn).toHaveBeenLastCalledWith("github", expect.anything());
  });

  it("Should offer no retry for a suspended or rate-limited account", () => {
    const failed = { status: "error", provider: "github" } as const;
    const outdated = { ...failed, error: "app_update_required" } as const;
    expect(signInMessage(outdated, "en")?.text).toContain("Update CompozyOS");
    expect(signInMessage(outdated, "pt-BR")?.text).toContain("Atualize o CompozyOS");
    expect(signInMessage({ ...failed, error: "account_suspended" }, "en")).toEqual({
      text: "This account is suspended.",
      action: "support",
    });
    expect(signInMessage({ ...failed, error: "rate_limited" }, "en")).toEqual({
      text: "Too many attempts. Try again in a few minutes.",
      action: null,
    });
  });

  it("Should name each provider in full, and link the terms, in Portuguese", async () => {
    await render(
      <LocaleProvider locale="pt-BR">
        <SignInView
          state={{ status: "error", error: "offline", provider: "google" }}
          onLanguage={noop}
          onProvider={noop}
          onRetry={noop}
        />
      </LocaleProvider>
    );
    for (const name of ["Continuar com a Apple", "Continuar com o Google", "Tentar de novo"]) {
      expect(screen.getByRole("button", { name })).toBeEnabled();
    }
    expect(screen.getByText("Google")).toBeOnTheScreen();
    expect(screen.getByRole("alert")).toHaveTextContent("Sem conexão com o CompozyOS.");
    expect(
      screen.getByText("Ao continuar, você aceita os Termos e a Privacidade")
    ).toBeOnTheScreen();
  });

  it("Should ignore a second start while a provider sheet is open", () => {
    const open = signInReducer(initialSignInState(), { type: "start", provider: "apple" });
    expect(signInReducer(open, { type: "start", provider: "google" })).toBe(open);
  });
});
