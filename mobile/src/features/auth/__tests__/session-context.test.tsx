import { act, fireEvent, render, screen } from "@testing-library/react-native";
import { Button, Text } from "react-native";

import type { AuthApi } from "@/data/data-source";
import { DataSourceProvider } from "@/data/data-source-context";
import { createFixtureDataSource } from "@/data/fixture-data-source";
import { fixtureFreeSession, fixtureSession } from "@/data/fixtures";

import { SessionProvider, useSession } from "../session-context";

function Probe() {
  const { state, signOut, updatePlan, completeDeletion } = useSession();
  return (
    <>
      <Text testID="state">
        {state.status === "signed_in"
          ? `signed_in ${state.session.plan}`
          : state.status === "signed_out"
            ? [state.reason, state.notice && JSON.stringify(state.notice)].filter(Boolean).join(" ")
            : state.status}
      </Text>
      <Button title="Purchased" onPress={() => updatePlan("pro")} />
      <Button title="Sign out" onPress={() => void signOut()} />
      <Button title="Deleted" onPress={() => completeDeletion("apple")} />
    </>
  );
}

async function renderSession(overrides: Partial<AuthApi>) {
  const source = createFixtureDataSource({ signedIn: true });
  await render(
    <DataSourceProvider value={{ ...source, auth: { ...source.auth, ...overrides } }}>
      <SessionProvider>
        <Probe />
      </SessionProvider>
    </DataSourceProvider>
  );
}

const expectState = (text: string) => expect(screen.getByTestId("state")).toHaveTextContent(text);

describe("SessionProvider", () => {
  it("Should open with the stored account, then take the plan of the cloud", async () => {
    let answer: (session: typeof fixtureSession) => void = () => undefined;
    await renderSession({
      restore: async () => fixtureFreeSession,
      refresh: () => new Promise(resolve => (answer = resolve)),
    });
    expectState("signed_in free");
    await act(async () => answer(fixtureSession));
    expectState("signed_in pro");
  });

  it("Should keep a purchased plan when an older cloud read answers late (US-003)", async () => {
    let answer: (session: typeof fixtureSession) => void = () => undefined;
    await renderSession({
      restore: async () => fixtureFreeSession,
      refresh: () => new Promise(resolve => (answer = resolve)),
    });
    await fireEvent.press(screen.getByRole("button", { name: "Purchased" }));
    await act(async () => answer(fixtureFreeSession));
    expectState("signed_in pro");
  });

  it("Should warn the user when the cloud did not confirm the sign-out (UT-053)", async () => {
    await renderSession({ signOut: async () => ({ revoked: false }) });
    await fireEvent.press(screen.getByRole("button", { name: "Sign out" }));
    expectState('user {"kind":"revoke_failed"}');
  });

  it("Should sign out when another device revokes this phone (US-007.AC-2)", async () => {
    let revoke: () => void = () => undefined;
    await renderSession({
      onRevoked: listener => {
        revoke = listener;
        return () => undefined;
      },
    });
    expectState("signed_in pro");
    await act(async () => revoke());
    expectState("revoked");
  });

  it("Should report a deletion before and after the revocation that it causes (US-006.AC-2)", async () => {
    let revoke: () => void = () => undefined;
    await renderSession({
      onRevoked: listener => {
        revoke = listener;
        return () => undefined;
      },
    });
    await act(async () => revoke());
    await fireEvent.press(screen.getByRole("button", { name: "Deleted" }));
    expectState('deleted {"kind":"deleted","storeSubscription":"apple"}');
    await act(async () => revoke());
    expectState('deleted {"kind":"deleted","storeSubscription":"apple"}');
  });
});
