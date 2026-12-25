import { getLocalePreference, setLocalePreference } from "@compozy/i18n";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { toast } from "@compozy/ui";
import { afterEach, expect, it, vi } from "vitest";
import { createDeferred } from "@/test/event-recorder";
import { browserApi } from "../../adapters/browser-api";
import { useBrowserTab } from "../../hooks/use-browser-tabs";
import { browserKeys } from "../../lib/query-keys";
import { promptFixtures } from "../../mocks/browser-window-fixtures";
import { browserTabFixture } from "../../mocks/browser-wire-fixtures";
import type { BrowserTab } from "../../types";
import { BrowserProfileConfirm } from "../browser-page-prompt-views";
import { BrowserPagePrompts } from "../browser-page-prompts";

const scope = { workspaceId: "orders", profile: "work" };
const tab = browserTabFixture({
  tab_id: "checkout",
  title: "Shop",
  url: "https://shop.example",
  runtime: "desktop",
  browser_profile: "default",
  control: {
    owner: "human:operator",
    epoch: 1,
    devtools: false,
    annotating: false,
    draining: false,
  },
  viewport: promptFixtures.viewport,
  vault_tainted: false,
  pending_dialog: null,
  pending_file_choosers: [],
});
const auth = { ...promptFixtures.auth, message: "https://accounts.example:8443/private?state=1" };
const answered = {
  action: "dialog",
  tab_id: tab.tab_id,
  title: tab.title,
  url: tab.url,
  epoch: 2,
  ok: true,
};
afterEach(() => {
  vi.restoreAllMocks();
});

function display(dialog: BrowserTab["pending_dialog"], agent = false, streamed = false) {
  const client = new QueryClient({ defaultOptions: { queries: { staleTime: Infinity } } });
  const current: BrowserTab = {
    ...tab,
    runtime: streamed ? "headless" : "desktop",
    control: agent ? { ...tab.control, owner: "agent:sess-private" } : tab.control,
    pending_dialog: dialog,
  };
  client.setQueryData(browserKeys.tab(scope, tab.tab_id), current);
  const get = vi.spyOn(browserApi, "get").mockResolvedValue(tab);
  const answer = vi.spyOn(browserApi, "answerDialog").mockResolvedValue(answered);
  const send = vi.fn(() => true);
  const onFirstPress = vi.fn(async () => true);
  function Page() {
    const query = useBrowserTab(scope, tab.tab_id);
    if (!query.data) return null;
    return (
      <BrowserPagePrompts
        scope={scope}
        tab={query.data}
        onFirstPress={onFirstPress}
        onRefresh={() => void query.refetch()}
        send={streamed ? send : undefined}
      />
    );
  }
  render(
    <QueryClientProvider client={client}>
      <Page />
    </QueryClientProvider>
  );
  return { current, get, answer, send, onFirstPress, client };
}

it.each(["OK", "Cancel", "Escape"])("takes control before a prompt answer via %s", async action => {
  const { answer, onFirstPress } = display(promptFixtures.dialog, true);
  const take = createDeferred<boolean>();
  onFirstPress.mockReturnValue(take.promise);
  if (action === "Escape") await userEvent.keyboard("{Escape}");
  else await userEvent.click(screen.getByRole("button", { name: action }));
  expect(onFirstPress).toHaveBeenCalledOnce();
  expect(answer).not.toHaveBeenCalled();
  expect(screen.getByRole("button", { name: "OK" })).toBeDisabled();
  take.resolve(true);
  await waitFor(() =>
    expect(answer).toHaveBeenCalledExactlyOnceWith(
      scope,
      tab.tab_id,
      expect.objectContaining({ accept: action === "OK", dialog_id: "dialog-1", document_gen: 5 })
    )
  );
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
});

it("translates a refused answer without resubmitting the dialog", async () => {
  const previous = getLocalePreference();
  const { answer } = display(promptFixtures.dialog);
  answer.mockResolvedValueOnce({ ...answered, ok: false });
  try {
    await userEvent.click(screen.getByRole("button", { name: "OK" }));
    const alert = await screen.findByRole("alert");
    expect(alert).toHaveTextContent("The page did not accept the answer. Try again.");
    act(() => {
      setLocalePreference("pt-BR");
    });
    expect(alert).toHaveTextContent("A página não aceitou a resposta. Tente novamente.");
    expect(answer).toHaveBeenCalledOnce();
  } finally {
    act(() => {
      setLocalePreference(previous);
    });
  }
});

it("keeps credentials local when a takeover fails or replaces the challenge", async () => {
  const { send, onFirstPress, get, current, client } = display(auth, true, true);
  get.mockResolvedValue(current);
  onFirstPress.mockResolvedValueOnce(false);
  const submit = screen.getByRole("button", { name: "Sign in" });
  await userEvent.type(screen.getByLabelText("Password"), "private");
  await userEvent.click(submit);
  expect(await screen.findByRole("alert")).toHaveTextContent("Could not take control");
  expect(screen.queryByText(/sess-private/)).toBeNull();
  expect(submit).toBeEnabled();
  onFirstPress.mockImplementationOnce(async () => {
    client.setQueryData(browserKeys.tab(scope, tab.tab_id), {
      ...current,
      pending_dialog: { ...auth, dialog_id: "next", message: "https://other.example" },
    });
    return true;
  });
  await userEvent.click(submit);
  await screen.findByRole("dialog", { name: "Sign in to other.example" });
  expect(send).not.toHaveBeenCalled();
});

it.each(["Sign in", "Cancel"])(
  "binds %s to the streamed challenge and waits for dismissal",
  async action => {
    const { client, get, send, answer } = display(auth, false, true);
    const submit = screen.getByRole("button", { name: action });
    await userEvent.type(screen.getByLabelText("Username"), "alex");
    await userEvent.type(screen.getByLabelText("Password"), "private");
    vi.useFakeTimers();
    try {
      await act(async () => {
        fireEvent.click(submit);
        await vi.advanceTimersByTimeAsync(200);
      });
      expect(send).toHaveBeenCalledExactlyOnceWith({
        type: "dialog",
        dialog_id: auth.dialog_id,
        document_gen: auth.document_gen,
        accept: action === "Sign in",
        prompt_text: "",
        username: action === "Sign in" ? "alex" : "",
        password: action === "Sign in" ? "private" : "",
      });
      expect(answer).not.toHaveBeenCalled();
      expect(submit).toBeDisabled();
      expect(get).not.toHaveBeenCalled();
      expect(screen.queryByRole("alert")).toBeNull();
      await act(async () => {
        // The stream invalidates this query when the daemon closes the dialog.
        await client.invalidateQueries({ queryKey: browserKeys.tab(scope, tab.tab_id) });
        await vi.advanceTimersByTimeAsync(1);
      });
      expect(screen.queryByRole("dialog")).toBeNull();
      await act(async () => {
        await vi.advanceTimersByTimeAsync(1000);
      });
      expect(get).toHaveBeenCalledOnce();
    } finally {
      vi.useRealTimers();
    }
  }
);

it.each([
  { dialog: { ...auth, dialog_id: undefined }, action: "Sign in" },
  { dialog: { ...auth, document_gen: undefined }, action: "Sign in" },
  { dialog: { ...promptFixtures.dialog, dialog_id: undefined }, action: "OK" },
  { dialog: { ...promptFixtures.dialog, document_gen: 0 }, action: "OK" },
])(
  "blocks $action without a complete identity and refreshes the request ($#)",
  async ({ dialog, action }) => {
    const { current, get, send, answer, onFirstPress } = display(dialog, true, true);
    get.mockResolvedValueOnce({
      ...current,
      pending_dialog: { ...promptFixtures.dialog, default_prompt: "Alex" },
    });
    expect(screen.getByRole("alert")).toHaveTextContent("The page changed");
    expect(screen.getByRole("button", { name: action })).toBeDisabled();
    await userEvent.keyboard("{Escape}");
    await userEvent.click(screen.getByRole("button", { name: "Refresh" }));
    expect(await screen.findByDisplayValue("Alex")).toBeEnabled();
    expect(onFirstPress).not.toHaveBeenCalled();
    expect(send).not.toHaveBeenCalled();
    expect(answer).not.toHaveBeenCalled();
    expect(screen.queryByRole("alert")).toBeNull();
  }
);

it("treats a changed default response as a replacement prompt", async () => {
  const { current, get, answer } = display(promptFixtures.dialog, false, true);
  get.mockResolvedValueOnce({
    ...current,
    pending_dialog: { ...promptFixtures.dialog, default_prompt: "Alex" },
  });
  await userEvent.click(screen.getByRole("button", { name: "OK" }));
  expect(await screen.findByDisplayValue("Alex")).toBeEnabled();
  expect(answer).toHaveBeenCalledOnce();
  expect(screen.queryByRole("alert")).toBeNull();
});

it("allows a retry when the daemon keeps the same socket challenge", async () => {
  const { send, current, get, answer } = display(auth, false, true);
  get.mockResolvedValueOnce(current);
  expect(screen.getByRole("dialog", { name: "Sign in to accounts.example:8443" })).toBeVisible();
  expect(screen.queryByText(/state=1/)).toBeNull();
  const submit = screen.getByRole("button", { name: "Sign in" });
  await userEvent.click(submit);
  expect(await screen.findByRole("alert")).toHaveTextContent("did not accept");
  expect(submit).toBeEnabled();
  await userEvent.click(submit);
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  expect(send).toHaveBeenCalledTimes(2);
  expect(answer).not.toHaveBeenCalled();
});

// UT-040 of Browser Quality: a native page has no stream, so HTTP carries the credentials.
it.each(["Sign in", "Cancel"])("binds %s to the challenge of a native page", async action => {
  const { answer, send } = display(auth);
  await userEvent.type(screen.getByLabelText("Username"), "alex");
  await userEvent.type(screen.getByLabelText("Password"), "private");
  await userEvent.click(screen.getByRole("button", { name: action }));
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  expect(answer).toHaveBeenCalledExactlyOnceWith(scope, tab.tab_id, {
    dialog_id: auth.dialog_id,
    document_gen: auth.document_gen,
    accept: action === "Sign in",
    prompt_text: "",
    ...(action === "Sign in" && { username: "alex", password: "private" }),
  });
  expect(send).not.toHaveBeenCalled();
});

it("asks again with an empty form after a native page refuses the credentials", async () => {
  const { current, get, answer } = display(auth);
  get.mockResolvedValueOnce({ ...current, pending_dialog: { ...auth, dialog_id: "dialog-3" } });
  await userEvent.type(screen.getByLabelText("Password"), "wrong");
  await userEvent.click(screen.getByRole("button", { name: "Sign in" }));
  await waitFor(() => expect(screen.getByLabelText("Password")).toHaveValue(""));
  expect(screen.queryByRole("alert")).toBeNull();
  await userEvent.type(screen.getByLabelText("Password"), "private");
  await userEvent.click(screen.getByRole("button", { name: "Sign in" }));
  await waitFor(() => expect(answer).toHaveBeenCalledTimes(2));
  expect(answer).toHaveBeenLastCalledWith(
    scope,
    tab.tab_id,
    expect.objectContaining({ dialog_id: "dialog-3", password: "private" })
  );
});

it("returns the focus to its opener, but not while another prompt replaces it", async () => {
  render(
    <>
      <button type="button">Back</button>
      <button type="button">Reload</button>
    </>
  );
  const opener = screen.getByRole("button", { name: "Reload" });
  const { client, current } = display(null);
  const show = (pending_dialog: BrowserTab["pending_dialog"]) =>
    act(() => {
      client.setQueryData(browserKeys.tab(scope, tab.tab_id), { ...current, pending_dialog });
    });
  act(() => opener.focus());
  show(auth);
  await waitFor(() => expect(screen.getByRole("dialog")).toHaveFocus());
  show(null);
  await waitFor(() => expect(opener).toHaveFocus());
  show(auth);
  await waitFor(() => expect(screen.getByRole("dialog")).toHaveFocus());
  show({ ...auth, dialog_id: "dialog-3", message: "https://other.example" });
  const next = await screen.findByRole("dialog", { name: "Sign in to other.example" });
  expect(next).toHaveFocus();
  show(null);
  await waitFor(() => expect(opener).toHaveFocus());
});

it("offers only OK for an alert", async () => {
  const { answer } = display({ ...promptFixtures.dialog, type: "alert" });
  expect(screen.getAllByRole("button")).toHaveLength(1);
  await userEvent.click(screen.getByRole("button", { name: "OK" }));
  expect(answer).toHaveBeenCalledWith(scope, tab.tab_id, expect.objectContaining({ accept: true }));
});

it.each(["Leave", "Stay"])("maps %s to the browser's beforeunload decision", async choice => {
  const { answer } = display({ ...promptFixtures.dialog, type: "beforeunload" });
  expect(screen.getByRole("dialog", { name: "Leave this page?" })).toBeVisible();
  await userEvent.click(screen.getByRole("button", { name: choice }));
  expect(answer).toHaveBeenCalledWith(
    scope,
    tab.tab_id,
    expect.objectContaining({ accept: choice === "Leave" })
  );
});

it("reports a failed page selection", async () => {
  const error = vi.spyOn(toast, "error").mockReturnValue("send-error");
  render(
    <BrowserPagePrompts
      tab={tab}
      scope={scope}
      menu={promptFixtures.menu}
      onDismissMenu={vi.fn()}
      onRefresh={vi.fn()}
      send={() => false}
    />
  );
  await userEvent.click(await screen.findByRole("option", { name: "Express" }));
  expect(error).toHaveBeenCalledWith("The page disconnected. Try again.");
});

it.each([
  [true, 1, "Move 1 tab to streamed"],
  [false, 3, "Move 3 tabs to this computer"],
] as const)("names the destination when desktop is %s", (desktop, count, name) => {
  render(
    <BrowserProfileConfirm
      desktop={desktop}
      profile="Shop"
      count={count}
      clear={false}
      pending={false}
      disabled={false}
      onClose={vi.fn()}
      onConfirm={vi.fn()}
    />
  );
  expect(screen.getByRole("button", { name })).toBeEnabled();
});
