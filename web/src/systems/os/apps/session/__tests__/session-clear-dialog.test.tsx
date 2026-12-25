// Suite: the clear-conversation confirmation of a session window
// Invariant: the dialog is the only place that shows a clear, so it stays open until the daemon
// answers, shows a refusal with the same button ready for another try, and closes only when the
// conversation is clear.
// Owning layer: useSessionClearDialog and the dialog that it drives. Boundary: the clear request.
import { QueryClient, QueryClientProvider, useMutation } from "@tanstack/react-query";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { useSessionClearDialog } from "@/hooks/routes/use-session-clear-dialog";

import { SessionClearDialog } from "../session-window-dialogs";

const REFUSAL = "Cannot clear the session while a prompt is running";
const clearConversation = vi.fn<() => Promise<void>>();

function ClearControl({ available = true }: { available?: boolean }) {
  const clear = useMutation({ mutationFn: clearConversation });
  const dialog = useSessionClearDialog({
    handleClear: onCleared => clear.mutate(undefined, { onSuccess: onCleared }),
    isClearing: clear.isPending,
    resetClear: clear.reset,
  });
  return (
    <>
      <button type="button" onClick={dialog.openDialog}>
        Open
      </button>
      <SessionClearDialog
        available={available}
        error={clear.error?.message ?? null}
        isClearing={clear.isPending}
        onConfirm={dialog.confirmClear}
        onOpenChange={dialog.setOpen}
        open={dialog.open}
      />
    </>
  );
}

function renderControl(props?: { available?: boolean }) {
  const queryClient = new QueryClient({ defaultOptions: { mutations: { retry: false } } });
  return render(
    <QueryClientProvider client={queryClient}>
      <ClearControl {...props} />
    </QueryClientProvider>
  );
}

describe("Session clear dialog", () => {
  beforeEach(() => clearConversation.mockReset());

  it("Should stay open with the reason after a refusal and close after the retry succeeds", async () => {
    const user = userEvent.setup();
    clearConversation.mockRejectedValueOnce(new Error(REFUSAL));
    renderControl();
    await user.click(screen.getByRole("button", { name: "Open" }));

    await user.click(screen.getByTestId("composer-clear-confirm"));

    expect(await screen.findByRole("alert")).toHaveTextContent(REFUSAL);
    expect(screen.getByTestId("composer-clear-confirm")).toBeEnabled();

    clearConversation.mockResolvedValueOnce(undefined);
    await user.click(screen.getByTestId("composer-clear-confirm"));

    await waitFor(() =>
      expect(screen.queryByTestId("composer-clear-dialog")).not.toBeInTheDocument()
    );
    expect(clearConversation).toHaveBeenCalledTimes(2);
  });

  it("Should not close on Escape while the daemon clears the conversation", async () => {
    const user = userEvent.setup();
    let answer = () => {};
    clearConversation.mockReturnValueOnce(
      new Promise<void>(resolve => {
        answer = resolve;
      })
    );
    renderControl();
    await user.click(screen.getByRole("button", { name: "Open" }));
    await user.click(screen.getByTestId("composer-clear-confirm"));
    await waitFor(() => expect(screen.getByTestId("composer-clear-confirm")).toBeDisabled());

    await user.keyboard("{Escape}");

    expect(screen.getByTestId("composer-clear-dialog")).toBeInTheDocument();
    answer();
    await waitFor(() =>
      expect(screen.queryByTestId("composer-clear-dialog")).not.toBeInTheDocument()
    );
  });

  it("Should say why it cannot clear a session that started to work", async () => {
    const user = userEvent.setup();
    renderControl({ available: false });
    await user.click(screen.getByRole("button", { name: "Open" }));

    expect(screen.getByTestId("composer-clear-confirm")).toBeDisabled();
    expect(screen.getByRole("status")).toHaveTextContent(
      "You can clear the conversation when the session is idle."
    );
  });
});
