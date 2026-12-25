import type { Locale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/settings_mcp";
import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";
import { useSelector, useStore, type StoreFromStoreLogicCreator } from "@xstate/store-react";
import { useEffect, useEffectEvent, useRef, useState } from "react";

import {
  createMCPAuthorizeLogic,
  type MCPAuthorizeBegin,
  type MCPAuthorizeError,
  type MCPAuthorizeExchange,
  type MCPAuthorizePriorStatus,
  type MCPAuthorizeState,
} from "../stores/mcp-authorize-store";
import { mcpScopeEscalationScopes, normalizeMCPAuthScopes } from "../lib/mcp-authorize-model";
import { mcpPanelAnchor, type MCPPanelAnchor } from "../lib/mcp-panel-anchor";
import { openMCPSignInWindow, type MCPSignInWindow } from "../lib/mcp-sign-in-window";
import type { SettingsMCPAuthFilter, SettingsMCPServerEntry } from "../types";
import { useBeginMCPAuth, useExchangeMCPAuth } from "./use-mcp-auth-mutations";
import { useSettingsMCPServer } from "./use-settings-collections";

export type { MCPAuthorizePriorStatus, MCPAuthorizeState };
export type MCPAuthorizePhase = MCPAuthorizeState["phase"];

export function isMCPAuthorizeAwaiting(phase: MCPAuthorizePhase): boolean {
  return phase === "waiting" || phase === "manual" || phase === "exchanging";
}

export function isMCPAuthorizePending(phase: MCPAuthorizePhase): boolean {
  return phase === "reviewing_scopes" || phase === "beginning" || isMCPAuthorizeAwaiting(phase);
}

function authorizeErrorMessage(error: MCPAuthorizeError, locale: Locale): string {
  if (typeof error === "string") return error;
  switch (error.kind) {
    case "invalidRedirect":
      return m.settings_mcp_callback_url_must_be_a_complete_http_or({}, { locale });
    case "missingCredential":
      return m.settings_mcp_the_provider_did_not_return_a_confirmed_credential({}, { locale });
    case "begin":
      return m.settings_mcp_sign_in_couldnt_start({}, { locale });
    case "exchange":
      return m.settings_mcp_sign_in_couldnt_be_finished({}, { locale });
  }
}

const mcpAuthorizeLogic = createMCPAuthorizeLogic();

interface MCPAuthorizeOptions {
  computerId?: ComputerId;
  dismissOnConfirmation?: boolean;
  onConfirmed?: (server: string, filter: SettingsMCPAuthFilter) => void;
}

interface MCPAuthorizeModelOptions extends MCPAuthorizeOptions {
  pollDefinition?: boolean;
}

function useMCPAuthorizeDefinitionPoll(
  state: MCPAuthorizeState,
  store: StoreFromStoreLogicCreator<typeof mcpAuthorizeLogic>,
  { computerId, pollDefinition = false }: MCPAuthorizeModelOptions,
  onConfirmed: (server: string) => void
) {
  const active = state.phase === "idle" ? null : state;
  const query = useSettingsMCPServer(active?.server ?? "", active?.filter ?? {}, {
    enabled: pollDefinition && active !== null,
    refetchInterval: 2000,
    computerId,
  });
  const server = active ? (query.data?.server ?? null) : null;
  const status = server?.auth_status;
  const observeDefinitionStatus = useEffectEvent((status: string, tokenPresent: boolean) => {
    store.trigger.statusObserved({ onConfirmed, status, tokenPresent });
  });
  useEffect(() => {
    if (pollDefinition && isMCPAuthorizeAwaiting(state.phase) && status) {
      // oxlint-disable-next-line react-doctor/no-pass-data-to-parent, react-doctor/no-pass-live-state-to-parent -- statusObserved feeds the polled server auth status into the XState sign-in store, an external system, not parent React state: a browser callback finishes outside this window, so only this poll can confirm it.
      observeDefinitionStatus(status.status, status.token_present);
    }
  }, [pollDefinition, state.phase, status]);
  return { server, scope: active?.filter.scope ?? "user", query };
}

export function useMCPAuthorize(options: MCPAuthorizeOptions = {}) {
  return useMCPAuthorizeModel(options).authorize;
}

export function useMCPAuthorizeModel(options: MCPAuthorizeModelOptions = {}) {
  const locale = useLocale();
  const mode = isRemoteComputerId(options.computerId) ? "manual" : "automatic";
  const beginMutation = useBeginMCPAuth(options.computerId);
  const exchangeMutation = useExchangeMCPAuth(options.computerId);
  const store = useStore(mcpAuthorizeLogic);
  const state = useSelector(store, snapshot => snapshot.context);
  const [anchor, setAnchor] = useState<MCPPanelAnchor | null>(null);
  // The browser tab reserved by the click that starts a sign-in; the begin's answer navigates it.
  const signInWindow = useRef<MCPSignInWindow | null>(null);
  const reserveSignInWindow = () => {
    signInWindow.current?.close();
    signInWindow.current = openMCPSignInWindow();
  };
  const releaseSignInWindow = () => {
    signInWindow.current?.close();
    signInWindow.current = null;
  };
  // A host that unmounts mid-sign-in gives back a tab nobody will navigate and drops its reference.
  useEffect(
    () => () => {
      signInWindow.current?.close();
      signInWindow.current = null;
    },
    []
  );
  const onConfirmed = (server: string) => {
    if (state.phase !== "idle") options.onConfirmed?.(server, state.filter);
  };
  const beginExecution: MCPAuthorizeBegin = input => {
    const scopeApproval = input.scopeApproval;
    const scopes = normalizeMCPAuthScopes(scopeApproval?.approvedScopes ?? []);
    const explicitScopeApproval =
      scopeApproval?.approveScopeEscalation === true && scopes.length > 0;
    // A manual sign-in happens on another computer: nothing opens here.
    const reserved = input.mode === "manual" ? null : signInWindow.current;
    const settle = () => {
      if (signInWindow.current === reserved) signInWindow.current = null;
    };
    const request = beginMutation.mutateAsync({
      name: input.server,
      filter: input.filter,
      body: {
        mode: input.mode,
        ...(explicitScopeApproval
          ? { approve_scope_escalation: true, approved_scopes: scopes }
          : {}),
      },
    });
    if (!reserved) return request;
    return request.then(
      response => {
        if (signInWindow.current === reserved) reserved.navigate(response.authorization_url);
        settle();
        return response;
      },
      (error: unknown) => {
        reserved.close();
        settle();
        throw error;
      }
    );
  };
  const exchangeExecution: MCPAuthorizeExchange = input =>
    exchangeMutation.mutateAsync({ name: input.server, filter: input.filter, body: input.body });

  /**
   * Starts a sign-in from a click. `trigger` is the control the panel opens beside; the browser
   * opens on its own unless the server first asks for more access.
   */
  const requestAuthorize = (
    filter: SettingsMCPAuthFilter,
    server: SettingsMCPServerEntry,
    trigger: HTMLElement
  ) => {
    // The live phase, not this render's: a second press in the same tick must not open a tab.
    if (store.getSnapshot().context.phase !== "idle") return;
    setAnchor(mcpPanelAnchor(trigger));
    const prior: MCPAuthorizePriorStatus = {
      status: server.auth_status?.status ?? "needs_login",
      tokenPresent: Boolean(server.auth_status?.token_present),
    };
    const approvedScopes = mcpScopeEscalationScopes(server);
    if (approvedScopes.length > 0) {
      store.trigger.scopeEscalationRequested({
        approvedScopes,
        dismissOnConfirmation: options.dismissOnConfirmation ?? false,
        server: server.name,
        mode,
        prior,
        filter,
      });
      return;
    }
    if (mode === "automatic") reserveSignInWindow();
    store.trigger.authorizeRequested({
      begin: beginExecution,
      dismissOnConfirmation: options.dismissOnConfirmation ?? false,
      server: server.name,
      prior,
      filter,
      mode,
    });
  };

  const activeState = state.phase === "idle" ? null : state;
  const filter = activeState?.filter ?? null;
  const definition = useMCPAuthorizeDefinitionPoll(state, store, options, onConfirmed);
  const beginResponse = "begin" in state ? state.begin : null;
  const error = state.phase === "failed" ? authorizeErrorMessage(state.error, locale) : null;

  const authorize = {
    phase: state.phase,
    server: activeState?.server ?? null,
    filter,
    begin: beginResponse,
    error,
    prior: activeState?.prior ?? null,
    mode: activeState?.mode ?? null,
    approvedScopes: activeState?.scopeApproval?.approvedScopes ?? [],
    /** Where the sign-in panel opens: beside the control that started it. */
    anchor: activeState ? anchor : null,
    requestAuthorize,
    confirmScopeEscalation: () => {
      const current = store.getSnapshot().context;
      if (current.phase !== "reviewing_scopes") return;
      if (current.mode === "automatic") reserveSignInWindow();
      store.trigger.scopeEscalationConfirmed({ begin: beginExecution });
    },
    retryBegin: () => {
      const current = store.getSnapshot().context;
      if (current.phase !== "failed") return;
      if (current.mode !== "manual") reserveSignInWindow();
      store.trigger.beginRetried({ begin: beginExecution });
    },
    enterManual: () => {
      releaseSignInWindow();
      store.trigger.manualAuthorizationRequested({ begin: beginExecution });
    },
    submitManual: (value: string) => {
      if (state.phase === "failed" && state.stage === "completion") {
        store.trigger.manualCompletionRetried({ exchange: exchangeExecution, onConfirmed, value });
        return;
      }
      store.trigger.manualRedirectSubmitted({ exchange: exchangeExecution, onConfirmed, value });
    },
    acknowledgeStatus: (status: string, tokenPresent: boolean) =>
      store.trigger.statusObserved({ onConfirmed, status, tokenPresent }),
    cancel: () => {
      releaseSignInWindow();
      store.trigger.authorizationCancelled();
    },
  };
  return { authorize, ...definition };
}

export type UseMCPAuthorizeReturn = ReturnType<typeof useMCPAuthorize>;
