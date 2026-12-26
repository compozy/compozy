import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/computers";
import { useCallback, useEffect, useEffectEvent, useMemo, useRef, useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";

import { useCurrentWindowLiveDataEnabled } from "@/hooks/use-window-live-data";
import { toast } from "@compozy/ui";

import {
  addAccountComputer,
  answerComputerSetup,
  cancelComputerSetup,
  ComputersApiError,
  fetchComputerSetupStatus,
  openComputersStream,
  startSSHComputerSetup,
} from "../adapters/computers-api";
import type { SshTargetDraft } from "../components/add-computer-ssh-picker";
import { computerRegistryKeys } from "../lib/query-keys";
import { availableComputersOptions, computerSSHHostsOptions } from "../lib/query-options";
import {
  extractLiveHostKeyPrompt,
  isSetupLinkedCommitReached,
  toLiveSshStage,
  type LiveHostKeyPromptInfo,
} from "../lib/ssh-setup-view";
import { toAvailableComputerView, toSSHHostSuggestionView } from "../lib/computer-view";
import type {
  AccountUnaddedComputerFixture,
  SshHostSuggestionFixture,
} from "../lib/remote-computers-types";
import type { AddComputerMethod, AddComputerSshStage } from "../lib/computer-setup-types";
import type { ComputerPayload, ComputerSetupStatusPayload } from "../types";

export interface AddComputerLiveController {
  method: AddComputerMethod;
  setMethod: (method: AddComputerMethod) => void;
  draft: SshTargetDraft;
  setDraft: (draft: SshTargetDraft) => void;
  sshStage: AddComputerSshStage;
  setupStatus: ComputerSetupStatusPayload | null;
  hostKeyPrompt: LiveHostKeyPromptInfo | null;
  secretCountdownSeconds: number;
  secretError: string | null;
  isAgentInitiated: boolean;
  linkedCommitReached: boolean;
  addedIds: readonly string[];
  detectedCommandComputer: AccountUnaddedComputerFixture | null;
  onStartSsh: () => void;
  onTrustHost: () => void;
  onDeclineHost: () => void;
  onSubmitSecret: (secret: string) => void;
  onConfirmCancel: () => void;
  onRetrySetup: () => void;
  onAddAccountComputer: (computer: AccountUnaddedComputerFixture) => void;
  onBackToPicker: () => void;
  onRemoveLinked: () => void;
}

const EMPTY_DRAFT: SshTargetDraft = {
  host: "",
  user: "",
  port: "22",
  name: "",
};

// The SSH runner gives each prompt two minutes, separate from the command budget.
const SECRET_PROMPT_TIMEOUT_SECONDS = 120;

export interface UseLiveAddComputerInput {
  open: boolean;
  signedIn: boolean;
  addedComputers: readonly ComputerPayload[];
  onOpenModal?: () => void;
  onRequestRemoveById?: (computerId: string) => void;
  onPlanRequired?: () => void;
}

export function useLiveAddComputer({
  open,
  signedIn,
  addedComputers,
  onOpenModal,
  onRequestRemoveById,
  onPlanRequired,
}: UseLiveAddComputerInput) {
  const locale = useLocale();
  const live = useCurrentWindowLiveDataEnabled();
  const showSecretPrompt = useEffectEvent(() => onOpenModal?.());
  // An agent can request operator input while Settings is in the background.
  // These events do not replay. Keep the shared listener, but suspend ordinary reads.
  const activeDialog = signedIn && live && open;
  const setupStreamEnabled = activeDialog || (signedIn && onOpenModal !== undefined);

  const queryClient = useQueryClient();

  const [method, setMethod] = useState<AddComputerMethod>("ssh");
  const [draft, setDraft] = useState<SshTargetDraft>(EMPTY_DRAFT);
  const [setupId, setSetupId] = useState<string | null>(null);
  const [setupStatus, setSetupStatus] = useState<ComputerSetupStatusPayload | null>(null);
  const [secretCountdownSeconds, setSecretCountdownSeconds] = useState(
    SECRET_PROMPT_TIMEOUT_SECONDS
  );
  const [secretError, setSecretError] = useState<string | null>(null);
  const [isAgentInitiated, setIsAgentInitiated] = useState(false);
  const [addedIds, setAddedIds] = useState<string[]>([]);
  const [baselineAvailableIds, setBaselineAvailableIds] = useState<ReadonlySet<string> | null>(
    null
  );

  const activeSetupIdRef = useRef<string | null>(null);
  useEffect(() => {
    activeSetupIdRef.current = setupId;
  }, [setupId]);

  const sshHostsQuery = useQuery(computerSSHHostsOptions(activeDialog));
  const availableQuery = useQuery({
    ...availableComputersOptions(activeDialog),
    refetchInterval: activeDialog && method === "command" ? 3000 : false,
  });

  const sshSuggestions = useMemo<SshHostSuggestionFixture[]>(() => {
    return (sshHostsQuery.data?.hosts ?? []).map(host =>
      toSSHHostSuggestionView(host, addedComputers)
    );
  }, [sshHostsQuery.data?.hosts, addedComputers]);

  const unaddedComputers = useMemo<AccountUnaddedComputerFixture[]>(() => {
    const items: AccountUnaddedComputerFixture[] = [];
    for (const computer of availableQuery.data?.computers ?? []) {
      if (!computer.added) {
        items.push(toAvailableComputerView(computer));
      }
    }
    return items;
  }, [availableQuery.data?.computers]);

  const handleSetMethod = useCallback(
    (next: AddComputerMethod) => {
      setMethod(next);
      if (next === "command") {
        const baseline = new Set<string>();
        for (const item of availableQuery.data?.computers ?? []) {
          if (!item.added) baseline.add(item.id);
        }
        setBaselineAvailableIds(baseline);
      } else {
        setBaselineAvailableIds(null);
      }
    },
    [availableQuery.data?.computers]
  );

  const detectedCommandComputer = useMemo<AccountUnaddedComputerFixture | null>(() => {
    if (method !== "command" || baselineAvailableIds === null) return null;
    const newlyLinked = unaddedComputers.find(item => !baselineAvailableIds.has(item.id));
    return newlyLinked ?? null;
  }, [method, baselineAvailableIds, unaddedComputers]);

  const syncSetupStatus = useCallback(
    async (id: string) => {
      try {
        const next = await fetchComputerSetupStatus(id);
        if (activeSetupIdRef.current !== id) return;
        setSetupStatus(next);
        if (next.state === "done") {
          void queryClient.invalidateQueries({ queryKey: computerRegistryKeys.all });
        }
      } catch {
        // Ignore transient fetch failures; SSE stream or retry will refresh.
      }
    },
    [queryClient]
  );

  // Listen to `/api/computers/stream` for `computer.setup` events — including agent-initiated
  // secret handoffs (`needs_operator_secret`) even when the dialog starts closed.
  useEffect(() => {
    if (!setupStreamEnabled) return;
    return openComputersStream({
      onComputerSetup: change => {
        const incomingSetupId = change.setup_id;
        if (!incomingSetupId) return;

        // Agent-initiated secret prompt handoff (`_uiux.md` U2): auto-open Add computer dialog.
        if (
          change.state === "needs_operator_secret" &&
          incomingSetupId !== activeSetupIdRef.current
        ) {
          setSetupId(incomingSetupId);
          setIsAgentInitiated(true);
          setMethod("ssh");
          setSecretCountdownSeconds(SECRET_PROMPT_TIMEOUT_SECONDS);
          setSecretError(null);
          setSetupStatus({
            setup_id: incomingSetupId,
            computer_id: change.computer_id ?? null,
            state: change.state,
            step: change.step ?? "connect",
            prompt: change.prompt ?? null,
            prompt_kind: change.prompt?.kind ?? "secret",
            error: change.error ?? null,
          });
          if (change.prompt?.host) {
            setDraft(prev => ({
              ...prev,
              host: change.prompt?.host || prev.host,
              name: prev.name || change.prompt?.host || "",
            }));
          }
          showSecretPrompt();
          return;
        }

        if (incomingSetupId !== activeSetupIdRef.current) return;

        setSetupStatus(prev => ({
          setup_id: incomingSetupId,
          computer_id: change.computer_id ?? prev?.computer_id ?? null,
          state: change.state ?? prev?.state ?? "running",
          step: change.step ?? prev?.step ?? "admit",
          prompt: change.prompt !== undefined ? change.prompt : (prev?.prompt ?? null),
          prompt_kind: change.prompt?.kind ?? prev?.prompt_kind,
          error: change.error !== undefined ? change.error : (prev?.error ?? null),
        }));

        if (change.state === "needs_operator_secret") {
          setSecretCountdownSeconds(SECRET_PROMPT_TIMEOUT_SECONDS);
        }

        if (change.state === "done") {
          void queryClient.invalidateQueries({ queryKey: computerRegistryKeys.all });
        }
      },
      onReset: () => {
        if (activeSetupIdRef.current) {
          void syncSetupStatus(activeSetupIdRef.current);
        }
      },
    });
  }, [setupStreamEnabled, queryClient, syncSetupStatus]);

  // Poll setup status gently while actively running in case SSE frames are coalesced/missed.
  const sshStage = toLiveSshStage(setupStatus, { isAgentInitiated });
  useEffect(() => {
    if (!activeDialog || !setupId) return;
    if (
      sshStage !== "running" &&
      sshStage !== "trust_host" &&
      sshStage !== "password" &&
      sshStage !== "agent_secret"
    ) {
      return;
    }
    const timer = window.setInterval(() => {
      void syncSetupStatus(setupId);
    }, 1500);
    return () => window.clearInterval(timer);
  }, [activeDialog, setupId, sshStage, syncSetupStatus]);

  // Countdown timer for active secret prompts.
  useEffect(() => {
    if (sshStage !== "password" && sshStage !== "agent_secret") return;
    const deadline = Date.now() + SECRET_PROMPT_TIMEOUT_SECONDS * 1000;
    const timer = window.setInterval(() => {
      setSecretCountdownSeconds(Math.max(0, Math.ceil((deadline - Date.now()) / 1000)));
    }, 1000);
    return () => window.clearInterval(timer);
  }, [setupId, sshStage]);

  const resetSetup = useCallback(() => {
    setSetupId(null);
    setSetupStatus(null);
    setSecretError(null);
    setIsAgentInitiated(false);
    setSecretCountdownSeconds(SECRET_PROMPT_TIMEOUT_SECONDS);
  }, []);

  const handleStartSsh = useCallback(async () => {
    const trimmedHost = draft.host.trim();
    if (!trimmedHost) return;
    const matched = sshSuggestions.find(
      item => item.alias === trimmedHost || item.hostname === trimmedHost
    );
    const parsedPort = Number.parseInt(draft.port || String(matched?.port ?? 22), 10);
    setSecretError(null);
    setIsAgentInitiated(false);
    setSetupStatus({
      setup_id: "pending",
      computer_id: null,
      state: "running",
      step: "admit",
      prompt: null,
      error: null,
    });
    try {
      const started = await startSSHComputerSetup({
        host: trimmedHost,
        user: draft.user.trim() || matched?.user || undefined,
        port: Number.isFinite(parsedPort) && parsedPort > 0 ? parsedPort : undefined,
        name: draft.name.trim() || trimmedHost,
      });
      setSetupId(started.setup_id);
      setSetupStatus({
        setup_id: started.setup_id,
        computer_id: started.computer_id,
        state: "running",
        step: "admit",
        prompt: null,
        error: null,
      });
      void syncSetupStatus(started.setup_id);
    } catch (err) {
      if (err instanceof ComputersApiError) {
        setSetupStatus({
          setup_id: "error",
          computer_id: null,
          state: "failed",
          step: err.code === "plan_limit_reached" ? "admit" : "connect",
          prompt: null,
          error: {
            code: err.code,
            error: err.message,
            details: err.details,
          },
        });
        return;
      }
      setSetupStatus({
        setup_id: "error",
        computer_id: null,
        state: "failed",
        step: "connect",
        prompt: null,
        error: {
          error:
            err instanceof Error
              ? err.message
              : m.computers_failed_to_start_ssh_setup_9({}, { locale }),
        },
      });
    }
  }, [draft, sshSuggestions, syncSetupStatus, locale]);

  const handleTrustHost = useCallback(async () => {
    if (!setupId) return;
    try {
      await answerComputerSetup(setupId, { kind: "trust_host", accept: true });
      toast.success(
        m.computers_trusted_value_and_continued_setup(
          { value: String(draft.name || draft.host) },
          { locale }
        )
      );
      await syncSetupStatus(setupId);
    } catch (err) {
      toast.error(
        err instanceof Error ? err.message : m.computers_failed_to_trust_host_key({}, { locale })
      );
    }
  }, [setupId, draft.name, draft.host, syncSetupStatus, locale]);

  const handleDeclineHost = useCallback(async () => {
    if (!setupId) {
      resetSetup();
      return;
    }
    try {
      await answerComputerSetup(setupId, { kind: "trust_host", accept: false });
    } catch {
      // Ignore error on decline; reset local dialog view.
    }
    resetSetup();
    toast.message(m.computers_setup_cancelled_host_key_was_not_trusted({}, { locale }));
  }, [setupId, resetSetup, locale]);

  const handleSubmitSecret = useCallback(
    async (secret: string) => {
      if (!setupId) return;
      setSecretError(null);
      try {
        await answerComputerSetup(setupId, { kind: "secret", value: secret });
        await syncSetupStatus(setupId);
      } catch (err) {
        setSecretError(
          err instanceof Error ? err.message : m.computers_ssh_authentication_failed({}, { locale })
        );
      }
    },
    [setupId, syncSetupStatus, locale]
  );

  const handleConfirmCancel = useCallback(async () => {
    if (setupId && setupId !== "pending" && setupId !== "error") {
      try {
        await cancelComputerSetup(setupId);
      } catch (err) {
        if (err instanceof ComputersApiError && err.code === "computer_setup_linked") {
          void syncSetupStatus(setupId);
          toast.message(
            m.computers_this_computer_is_already_linked_remove_it_instead({}, { locale })
          );
          return;
        }
      }
    }
    resetSetup();
    toast.message(m.computers_setup_cancelled({}, { locale }));
  }, [setupId, resetSetup, syncSetupStatus, locale]);

  const handleAddAccountComputer = useCallback(
    async (computer: AccountUnaddedComputerFixture) => {
      try {
        await addAccountComputer(computer.id, computer.name);
        setAddedIds(current =>
          current.includes(computer.id) ? current : [...current, computer.id]
        );
        void queryClient.invalidateQueries({ queryKey: computerRegistryKeys.all });
        toast.success(
          m.computers_added_name_to_your_computers({ name: computer.name }, { locale })
        );
      } catch (err) {
        if (
          err instanceof ComputersApiError &&
          (err.code === "plan_required" || err.code === "plan_limit_reached")
        ) {
          toast.error(
            err.code === "plan_required"
              ? m.computers_this_computer_can_only_be_reached_through_the_hosted_route_pro(
                  {},
                  { locale }
                )
              : m.computers_free_includes_1_remote_computer_upgrade_to_pro({}, { locale })
          );
          onPlanRequired?.();
          return;
        }
        toast.error(
          err instanceof Error
            ? err.message
            : m.computers_failed_to_add_name({ name: computer.name }, { locale })
        );
      }
    },
    [onPlanRequired, queryClient, locale]
  );

  const handleRemoveLinked = useCallback(() => {
    const computerId = setupStatus?.computer_id;
    if (computerId && onRequestRemoveById) {
      onRequestRemoveById(computerId);
    }
  }, [setupStatus?.computer_id, onRequestRemoveById]);

  const hostKeyPrompt = extractLiveHostKeyPrompt(setupStatus, draft.host, draft.port);
  const linkedCommitReached = isSetupLinkedCommitReached(setupStatus);

  const controller: AddComputerLiveController = {
    method,
    setMethod: handleSetMethod,
    draft,
    setDraft,
    sshStage,
    setupStatus,
    hostKeyPrompt,
    secretCountdownSeconds,
    secretError,
    isAgentInitiated,
    linkedCommitReached,
    addedIds,
    detectedCommandComputer,
    onStartSsh: () => void handleStartSsh(),
    onTrustHost: () => void handleTrustHost(),
    onDeclineHost: () => void handleDeclineHost(),
    onSubmitSecret: secret => void handleSubmitSecret(secret),
    onConfirmCancel: () => void handleConfirmCancel(),
    onRetrySetup: () => void handleStartSsh(),
    onAddAccountComputer: item => void handleAddAccountComputer(item),
    onBackToPicker: resetSetup,
    onRemoveLinked: handleRemoveLinked,
  };

  return {
    sshSuggestions,
    unaddedComputers,
    availableError: availableQuery.error,
    controller,
    resetSetup,
  };
}
