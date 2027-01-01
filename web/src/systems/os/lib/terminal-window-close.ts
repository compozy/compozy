import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/shell_commands";
import { createAtom } from "@xstate/store";
import { toast } from "@compozy/ui";
import type { QueryClient } from "@tanstack/react-query";
import { isRemoteComputerId, normalizeComputerId, type ComputerId } from "@/lib/computer-scope";
import type { TerminalActivity, TerminalInfo } from "@/systems/terminal/window-close";
import {
  GLOBAL_DESKTOP_WORKSPACE_ID,
  WINDOW_BINDING_SEARCH_KEY,
  focusedWorkspaceSelector,
  windowDataScope,
} from "@/systems/workspace";
import type { WindowCloseGuard } from "./window-close-targets";

type TerminalApi = typeof import("@/systems/terminal/window-close");

interface CloseTarget {
  computerId: ComputerId;
  workspaceId: string;
  terminal: TerminalInfo;
}

interface ObservedTarget extends CloseTarget {
  // A daemon without the activity route always requires an explicit decision.
  activity: TerminalActivity | null;
}

interface CloseConfirmation {
  total: number;
  items: readonly {
    key: string;
    terminal: TerminalInfo;
    reasons: TerminalActivity["reasons"];
  }[];
  answer: (confirmed: boolean) => void;
}

function targetKey({ computerId, workspaceId, terminal }: CloseTarget): string {
  return JSON.stringify([
    computerId,
    workspaceId,
    terminal.id,
    terminal.profile_id,
    terminal.profile_name,
    terminal.created_at,
    terminal.run ?? 1,
    Boolean(terminal.ended),
  ]);
}

/** An ended terminal has no process, so its record closes without a question. */
function needsDecision({ terminal, activity }: ObservedTarget): boolean {
  return !terminal.ended && activity?.state !== "idle";
}

function remoteArgs(computerId: ComputerId): [ComputerId?] {
  return isRemoteComputerId(computerId) ? [computerId] : [];
}

function changedTerminal(): Error {
  return new Error(
    m.shell_commands_the_terminal_changed_while_closing_try_again({}, { locale: getLocale() })
  );
}

async function observeTarget(
  api: TerminalApi,
  target: CloseTarget
): Promise<ObservedTarget | null> {
  const { computerId, workspaceId, terminal } = target;
  if (terminal.ended) return { ...target, activity: null };
  try {
    const activity = await api.fetchTerminalActivity(
      workspaceId,
      terminal.id,
      { profile: terminal.profile_name },
      AbortSignal.timeout(15000),
      ...remoteArgs(computerId)
    );
    return { ...target, activity };
  } catch (error) {
    if (
      (error instanceof api.TerminalApiError || error instanceof api.TerminalProtocolError) &&
      [401, 403].includes(error.status)
    )
      throw error;
    if (
      error instanceof api.TerminalApiError &&
      (error.domainCode === "terminal_not_found" || error.domainCode === "terminal_expired")
    ) {
      return null;
    }
    // An unavailable observation requires an explicit decision. A later
    // recheck still requires a matching idle revision for every idle target.
    if (error instanceof api.TerminalApiError || error instanceof api.TerminalProtocolError) {
      if ([404, 405, 408, 429].includes(error.status) || error.status >= 500) {
        return { ...target, activity: null };
      }
    } else if (
      error instanceof TypeError ||
      ((error instanceof Error || error instanceof DOMException) &&
        ["TimeoutError", "NetworkError"].includes(error.name))
    ) {
      return { ...target, activity: null };
    }
    throw error;
  }
}

/** Closing the window of an ended terminal deletes its record and its saved output. */
async function dismissTarget(api: TerminalApi, target: ObservedTarget): Promise<void> {
  const { computerId, workspaceId, terminal } = target;
  try {
    await api.dismissTerminalRecord(
      workspaceId,
      terminal.id,
      terminal.run ?? 1,
      { profile: terminal.profile_name },
      AbortSignal.timeout(15000),
      ...remoteArgs(computerId)
    );
  } catch (error) {
    if (!(error instanceof api.TerminalApiError)) throw error;
    if (error.domainCode === "terminal_not_found") return;
    // Another client started it again, and this window must not hide the new run.
    if (error.status === 409) throw changedTerminal();
    throw error;
  }
}

async function terminateTarget(api: TerminalApi, target: ObservedTarget): Promise<void> {
  const { computerId, workspaceId, terminal, activity } = target;
  if (terminal.ended) return dismissTarget(api, target);
  const termination = activity?.state === "idle" ? { ifIdleRevision: activity.revision } : "HUP";
  try {
    const exit = await api.closeTerminal(
      workspaceId,
      terminal.id,
      { profile: terminal.profile_name, run: terminal.run },
      termination,
      AbortSignal.timeout(15000),
      ...remoteArgs(computerId)
    );
    if (exit === null) {
      throw new Error(
        m.shell_commands_terminal_termination_was_not_confirmed_try_again(
          {},
          { locale: getLocale() }
        )
      );
    }
  } catch (error) {
    if (error instanceof api.TerminalApiError && error.domainCode === "terminal_not_found") return;
    if (
      activity?.state === "idle" &&
      (error instanceof api.TerminalApiError || error instanceof api.TerminalProtocolError)
    ) {
      if (error.status === 409) throw changedTerminal();
      if ([400, 404, 405, 422, 501].includes(error.status)) {
        throw new Error(m.shell_commands_terminal_idle_close_refused({}, { locale: getLocale() }));
      }
    }
    throw error;
  }
}

/** Tracks one launcher across workspace and destination-profile changes. */
export const terminalWindowCreateKey = (windowId: string) =>
  ["terminal-window-create", windowId] as const;

/**
 * The All projects launcher's create in that window: a child of the window's
 * key, so close admission sees it while the project-window creation state,
 * which reads its own variables under the exact key, does not.
 */
export const terminalAggregateCreateKey = (windowId: string) =>
  [...terminalWindowCreateKey(windowId), "aggregate"] as const;

/** Operator-only orchestration; native window close remains view-only. */
export class TerminalWindowClose {
  readonly confirmation = createAtom<CloseConfirmation | null>(null);

  /** Rejects a pending confirmation when its shell binding is replaced. */
  cancel(): void {
    this.confirmation.get()?.answer(false);
  }

  private confirm(observed: readonly ObservedTarget[]): Promise<boolean> {
    const items = observed.flatMap<CloseConfirmation["items"][number]>(target => {
      if (!needsDecision(target)) return [];
      return [
        {
          key: targetKey(target),
          terminal: target.terminal,
          reasons: target.activity?.reasons ?? ["unverified"],
        },
      ];
    });
    if (items.length === 0) return Promise.resolve(true);
    return new Promise(resolve => {
      this.confirmation.set({
        items,
        total: observed.length,
        answer: confirmed => {
          this.confirmation.set(null);
          resolve(confirmed);
        },
      });
    });
  }

  /** Admits window removal only after every confirmed terminal close has settled successfully. */
  guard(workspaceId: string | null, queryClient: QueryClient): WindowCloseGuard {
    return async (targets, isCurrent) => {
      const windows = targets.filter(window => window.app === "terminal");
      if (windows.length === 0) return true;
      try {
        if (
          windows.some(
            window =>
              // The All projects launcher's create in this window, whatever it shows.
              queryClient.isMutating({ mutationKey: terminalAggregateCreateKey(window.id) }) > 0 ||
              // A project launcher's create; a window already showing a terminal
              // stays closable while it opens another.
              (!window.instanceKey &&
                queryClient.isMutating({
                  mutationKey: terminalWindowCreateKey(window.id),
                  exact: true,
                }) > 0)
          )
        ) {
          throw new Error(
            m.shell_commands_the_terminal_is_still_opening_try_closing_it(
              {},
              { locale: getLocale() }
            )
          );
        }
        const scopes = new Map<
          string,
          { computerId: ComputerId; workspaceId: string; ids: Set<string> }
        >();
        for (const window of windows) {
          if (!window.instanceKey) continue;
          const target = focusedWorkspaceSelector(
            windowDataScope(workspaceId, window.route.search[WINDOW_BINDING_SEARCH_KEY])
          );
          if (!target) {
            // An unbound window under All projects never resolved its terminal to
            // a scope (the aggregate binds every terminal it finds), so there is
            // nothing to terminate from it: close the view, as for terminal_not_found.
            if (workspaceId === GLOBAL_DESKTOP_WORKSPACE_ID) continue;
            throw new Error(
              m.shell_commands_select_the_terminals_workspace_before_closing_it(
                {},
                { locale: getLocale() }
              )
            );
          }
          const rawComputer = window.route.search.computer;
          const computerId = normalizeComputerId(
            typeof rawComputer === "string" ? rawComputer : undefined
          );
          const scopeKey = `${computerId}\0${target}`;
          const entry = scopes.get(scopeKey) ?? {
            computerId,
            workspaceId: target,
            ids: new Set<string>(),
          };
          entry.ids.add(window.instanceKey);
          scopes.set(scopeKey, entry);
        }
        if (scopes.size === 0) return true;
        // Keep the terminal bundle lazy until an operator actually closes one.
        const api = await import("@/systems/terminal/window-close");
        const readTargets = async () => {
          const groups = await Promise.all(
            [...scopes.values()].map(async ({ computerId, workspaceId: target, ids }) => {
              const terminals = await api.fetchTerminals(
                target,
                { all_profiles: true },
                AbortSignal.timeout(15000),
                ...remoteArgs(computerId)
              );
              return terminals.flatMap(terminal =>
                ids.has(terminal.id) && (terminal.state === "running" || terminal.ended)
                  ? [{ computerId, workspaceId: target, terminal }]
                  : []
              );
            })
          );
          return groups.flat();
        };

        const open = await readTargets();
        if (!isCurrent()) return false;
        const observed = (await Promise.all(open.map(target => observeTarget(api, target)))).filter(
          target => target !== null
        );
        if (!isCurrent()) return false;
        const confirmed = await this.confirm(observed);
        if (!confirmed || !isCurrent()) return false;

        // Reject a replaced terminal or profile before sending the first signal.
        const captured = new Map(observed.map(target => [targetKey(target), target]));
        const current = await readTargets();
        if (!isCurrent()) return false;
        let toClose = current.map(target => {
          const original = captured.get(targetKey(target));
          if (!original) throw changedTerminal();
          return original;
        });

        // A mixed group can spend minutes in the dialog. Recheck every idle
        // member before the batch, then let each DELETE enforce its own revision.
        if (toClose.length > 1 && observed.some(needsDecision)) {
          const checked = await Promise.all(
            toClose.map(async target => {
              if (target.terminal.ended || target.activity?.state !== "idle") return target;
              const latest = await observeTarget(api, target);
              if (!latest) return null;
              if (
                latest.activity?.state !== "idle" ||
                latest.activity.revision !== target.activity.revision
              ) {
                throw changedTerminal();
              }
              return target;
            })
          );
          toClose = checked.filter(target => target !== null);
          if (!isCurrent()) return false;
        }

        // A retry cannot overlap any outstanding request, even after partial failure.
        const results = await Promise.allSettled(
          toClose.map(target => terminateTarget(api, target))
        );
        const workspaceTargets = new Set([...scopes.values()].map(entry => entry.workspaceId));
        await queryClient.invalidateQueries({
          predicate: query =>
            query.queryKey[0] === "computer" &&
            query.queryKey[2] === "terminal" &&
            (query.queryKey[3] === "aggregate" || workspaceTargets.has(String(query.queryKey[4]))),
        });
        const failure = results.find(result => result.status === "rejected");
        if (failure) throw failure.reason;
        return isCurrent();
      } catch (error) {
        toast.error(m.shell_commands_could_not_close_terminal({}, { locale: getLocale() }), {
          description:
            error instanceof Error
              ? error.message
              : m.shell_commands_try_closing_the_window_again({}, { locale: getLocale() }),
        });
        return false;
      }
    };
  }
}
