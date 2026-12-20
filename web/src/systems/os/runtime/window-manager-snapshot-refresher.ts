import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/shell_commands";
import { fetchWindowManagerSnapshot } from "../adapters/window-manager-api";
import type { WindowManagerSnapshot } from "../lib/window-manager-types";

type SnapshotRefreshResult =
  | { status: "applied"; snapshot: WindowManagerSnapshot }
  | { status: "failed"; error: Error }
  | { status: "stale" };

/** Owns cancellation and stale-response rejection for snapshot refreshes. */
export class WindowManagerSnapshotRefresher {
  private controller: AbortController | null = null;

  reset(): void {
    this.controller?.abort();
    this.controller = null;
  }

  async refresh(
    workspaceId: string,
    profileId: string,
    bindingIsCurrent: () => boolean
  ): Promise<SnapshotRefreshResult> {
    this.controller?.abort();
    const controller = new AbortController();
    this.controller = controller;

    try {
      const snapshot = await fetchWindowManagerSnapshot(workspaceId, profileId, controller.signal);
      if (this.isStale(controller, bindingIsCurrent)) return { status: "stale" };
      return { status: "applied", snapshot };
    } catch (error) {
      if (this.isStale(controller, bindingIsCurrent)) return { status: "stale" };
      return {
        status: "failed",
        error:
          error instanceof Error
            ? error
            : new Error(
                m.shell_commands_unable_to_reload_the_window_layout({}, { locale: getLocale() })
              ),
      };
    } finally {
      if (this.controller === controller) this.controller = null;
    }
  }

  private isStale(controller: AbortController, bindingIsCurrent: () => boolean): boolean {
    return controller.signal.aborted || this.controller !== controller || !bindingIsCurrent();
  }
}
