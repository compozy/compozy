import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect, fn, waitFor, within } from "storybook/test";

import {
  MOVE_RELEASE_DIGEST,
  MOVE_RELEASE_DIGEST_STALE,
  MOVE_RELEASE_FILES,
  MOVE_RELEASE_FILES_STALE,
  MOVE_RELEASE_IGNORED,
  MOVE_RELEASE_IGNORED_STALE,
  MOVE_RELEASE_PATH,
  MOVE_RELEASE_REGENERABLE,
  MOVE_RELEASE_SIZE,
} from "../../mocks/session-move-fixtures";
import { SessionReleaseCheckoutDialogView } from "../session-release-checkout-dialog-view";

const meta: Meta<typeof SessionReleaseCheckoutDialogView> = {
  title: "systems/session/components/SessionReleaseCheckoutDialogView",
  component: SessionReleaseCheckoutDialogView,
  parameters: {
    layout: "fullscreen",
    docs: {
      description: {
        component:
          "Remove the kept worktree (`_uiux.md` S10). The preview lists what would be lost; Remove worktree sends the digest of that list.",
      },
    },
  },
  args: {
    open: true,
    onOpenChange: fn(),
    onConfirm: fn(),
    pending: false,
    path: MOVE_RELEASE_PATH,
    sizeLabel: MOVE_RELEASE_SIZE,
    targetName: "devbox",
    differingFiles: MOVE_RELEASE_FILES,
    previewDigest: MOVE_RELEASE_DIGEST,
    state: "differs",
  },
};

export default meta;
type Story = StoryObj<typeof meta>;

/** Reading the preview. */
export const Loading: Story = {
  args: { state: "loading", differingFiles: [], previewDigest: null },
};

/** Every tracked file exists on devbox. */
export const NoDifferences: Story = { args: { state: "clean", differingFiles: [] } };

/** Files here were not part of the move. */
export const Differences: Story = {
  play: async ({ canvasElement }) => {
    const body = within(canvasElement.ownerDocument.body);
    const list = await body.findByTestId("session-release-files");
    await expect(body.getByRole("list")).toBe(list);
    await expect(within(list).getAllByRole("listitem")).toHaveLength(MOVE_RELEASE_FILES.length);
    const viewport = list.closest('[data-slot="scroll-area-viewport"]');
    await waitFor(() => expect(viewport).toHaveAttribute("tabindex", "-1"));
  },
};

/** Both directories must be readable before removing the kept worktree. */
export const SimilarLongPaths: Story = {
  args: {
    path: "/projects/storefront/worktrees/payment-provider-checkout-accessibility",
    differingFiles: [
      { path: "packages/storefront/src/checkout/payment/production/confirm-payment.tsx" },
      { path: "packages/storefront/src/checkout/payment/preview/confirm-payment.tsx" },
      ...MOVE_RELEASE_FILES,
    ],
  },
  play: async ({ canvasElement }) => {
    const body = within(canvasElement.ownerDocument.body);
    const list = await body.findByTestId("session-release-files");
    const viewport = list.closest<HTMLElement>('[data-slot="scroll-area-viewport"]');
    if (!viewport) throw new Error("Missing file list viewport");
    await waitFor(() => expect(viewport.scrollHeight).toBeGreaterThan(viewport.clientHeight));
    await waitFor(() => expect(viewport.tabIndex).toBe(0));
    viewport.focus();
    await expect(viewport).toHaveFocus();
  },
};

/** Ignored items and regenerable folders go with the worktree too. */
export const IgnoredItems: Story = {
  args: {
    ignoredCount: MOVE_RELEASE_IGNORED.length,
    ignoredItems: MOVE_RELEASE_IGNORED,
    regenerableFolders: MOVE_RELEASE_REGENERABLE,
  },
};

/** `409 release_preview_stale`: the fresh list and the note; Remove re-arms after a pause. */
export const StalePreviewRefreshed: Story = {
  tags: ["play-fn"],
  args: {
    state: "stale",
    differingFiles: MOVE_RELEASE_FILES_STALE,
    ignoredCount: MOVE_RELEASE_IGNORED_STALE.length,
    ignoredItems: MOVE_RELEASE_IGNORED_STALE,
    regenerableFolders: MOVE_RELEASE_REGENERABLE,
    previewDigest: MOVE_RELEASE_DIGEST_STALE,
  },
  play: async ({ args, canvasElement }) => {
    const body = within(canvasElement.ownerDocument.body);
    await expect(await body.findByTestId("session-release-stale")).toBeVisible();
    const confirm = body.getByTestId("session-release-confirm");
    await waitFor(() => expect(confirm).toBeEnabled());
    confirm.click();
    await expect(args.onConfirm).toHaveBeenCalledWith(MOVE_RELEASE_DIGEST_STALE);
  },
};

/** Another session uses this worktree: refused. */
export const InUse: Story = {
  args: { state: "in-use", inUseBy: "Fix coupon rounding" },
};
