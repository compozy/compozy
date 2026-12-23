import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { use, useState } from "react";
import { isAutoComputerId, isRemoteComputerId } from "@/lib/computer-scope";
// The public barrel of the shell loads the apps, and they load this system.
import { OsShellContext } from "@/systems/os/contexts/os-shell-context";
import { browserLoginsApi, type BrowserWindowProof } from "../adapters/browser-logins-api";
import {
  defaultLoginSource,
  emptyLoginSource,
  hasLoginImport,
  needsPromptNotice,
  promptWasDenied,
  remoteFailure,
  type BrowserLoginImportFailure,
  type BrowserLoginImportPhase,
  type BrowserLoginImportTarget,
} from "../lib/browser-login-import";
import {
  browserLoginQueries,
  loginImportFailure,
  operationWaits,
} from "../lib/browser-login-queries";
import { browserKeys } from "../lib/query-keys";
import type {
  BrowserLoginImportChange,
  BrowserLoginImportRequest,
  BrowserLoginImportStatus,
  BrowserLoginOperation,
  BrowserLoginRemoval,
  BrowserLoginSource,
  BrowserProfileScope,
} from "../types";

interface StartInput {
  target: BrowserLoginImportTarget;
  source: string;
  keepInSync: boolean | null;
  announced: boolean;
}

/** The window client of this app. Without a shell there is none, and the daemon refuses a start. */
function useWindowProof() {
  const projection = use(OsShellContext)?.projection;
  return (): BrowserWindowProof => {
    const view = projection?.get();
    if (!view?.client || !view.clientAttachmentToken) return {};
    const { clientId, workspaceId } = view.client;
    return {
      "X-Compozy-Client-ID": clientId,
      "X-Compozy-Client-Token": view.clientAttachmentToken,
      ...(workspaceId ? { "X-Compozy-Client-Workspace": workspaceId } : {}),
    };
  };
}

function startBody({
  target,
  source,
  keepInSync,
  announced,
}: StartInput): BrowserLoginImportRequest {
  return {
    source_profile: source,
    sites: target.kind === "sites" ? target.sites : null,
    keep_in_sync: keepInSync,
    prompt_announced: announced,
    ...(target.kind === "request"
      ? {
          login_request: {
            workspace_id: target.workspaceId,
            tab_id: target.tabId,
            request_id: target.requestId,
          },
        }
      : {}),
  };
}

interface PhaseInput {
  starting: boolean;
  running: boolean;
  allowing: boolean;
  result?: BrowserLoginOperation["result"];
  failure?: BrowserLoginImportFailure;
  asksForSource: boolean;
  status?: BrowserLoginImportStatus;
}

function importPhase(input: PhaseInput): BrowserLoginImportPhase {
  const { status, failure, result } = input;
  if (input.allowing) return "prompt";
  if (input.starting) return "starting";
  if (input.running) return status?.needs_macos_prompt ? "prompt" : "importing";
  if (failure && !needsPromptNotice(failure)) return "failed";
  // The counts of the result arrive with the next status.
  if (status?.state === "importing") return "importing";
  if (result === "done") return "done";
  return input.asksForSource ? "source" : "idle";
}

/**
 * The import of the Chrome logins of one CompozyOS profile: its status, and the one action that this
 * surface started. Each surface has its own action, so a surface never shows the result of another.
 */
export function useBrowserLoginImport(
  scope: BrowserProfileScope,
  { enabled = true, interval = false }: { enabled?: boolean; interval?: number | false } = {}
) {
  const client = useQueryClient();
  const proof = useWindowProof();
  const local = !isRemoteComputerId(scope.computerId) && !isAutoComputerId(scope.computerId);
  const key = browserKeys.loginImport(scope);
  const query = useQuery({
    ...browserLoginQueries.status(scope, interval),
    enabled: enabled && local,
  });
  const status = query.data;
  const imported = hasLoginImport(status);

  const [target, setTarget] = useState<BrowserLoginImportTarget | null>(null);
  const [chosen, setChosen] = useState<string>();
  const [keepInSync, setKeepInSync] = useState(true);
  const [choosingSites, setChoosingSites] = useState(false);
  const [operationId, setOperationId] = useState("");

  const refresh = () => client.invalidateQueries({ queryKey: key, exact: true });
  function accept(next: BrowserLoginImportStatus) {
    client.setQueryData(key, next);
    if (next.operation_id) setOperationId(next.operation_id);
  }
  const sources = useMutation({
    mutationFn: () => browserLoginsApi.sources(scope, proof()),
    gcTime: 0,
  });
  const start = useMutation({
    mutationFn: (input: StartInput) => browserLoginsApi.start(scope, startBody(input), proof()),
    onSuccess: next => {
      accept(next);
      setChoosingSites(false);
    },
    onError: refresh,
  });
  const change = useMutation({
    mutationFn: (body: BrowserLoginImportChange) => browserLoginsApi.change(scope, body, proof()),
    onSuccess: accept,
    onError: refresh,
  });
  const remove = useMutation({
    mutationFn: () => browserLoginsApi.remove(scope, proof()),
    onSettled: refresh,
  });
  const operation = useQuery(browserLoginQueries.operation(scope, operationId, proof));

  const found: readonly BrowserLoginSource[] = sources.data ?? [];
  const source = found.some(item => item.id === chosen)
    ? chosen
    : defaultLoginSource(found, status);
  const siteQuery = useQuery({
    ...browserLoginQueries.sites(scope, source ?? "", proof),
    enabled: choosingSites && Boolean(source),
  });

  const running = Boolean(operationId) && operationWaits(operation.data?.result, operation.error);
  const failure =
    loginImportFailure(start.error ?? sources.error) ??
    (target && sources.data?.length === 0 ? emptyLoginSource : undefined) ??
    (operationId && !running
      ? (operation.data?.error ?? loginImportFailure(operation.error))
      : undefined);
  const changeFailure = loginImportFailure(change.error);
  const phase = importPhase({
    starting: sources.isPending || start.isPending,
    running,
    allowing: change.isPending && change.variables.prompt_announced === true,
    result: operation.data?.result,
    failure,
    asksForSource: target !== null && found.length > 1 && !operationId,
    status,
  });
  const busy = phase === "starting" || phase === "prompt" || phase === "importing";
  /** The operator reads it before a click that can open the macOS prompt. */
  const notice = Boolean(
    status?.needs_macos_prompt ||
    needsPromptNotice(failure) ||
    needsPromptNotice(changeFailure) ||
    promptWasDenied(failure)
  );

  function clearResult() {
    start.reset();
    setOperationId("");
  }
  function reset() {
    clearResult();
    if (sources.isError) sources.reset();
    setTarget(null);
    setChoosingSites(false);
  }

  async function readSources() {
    try {
      return await sources.mutateAsync();
    } catch {
      // The mutation holds the error, and the surface shows it.
      return [];
    }
  }
  async function begin(next: BrowserLoginImportTarget) {
    // The daemon refuses an import while another surface runs one.
    if (sources.isPending || start.isPending || running || change.isPending) return;
    clearResult();
    setTarget(next);
    let from = imported && next.kind !== "sites" ? status?.source_profile?.id : undefined;
    if (!from) {
      const list = found.length ? found : await readSources();
      // The operator chooses between several Chrome profiles before a macOS prompt can open.
      if (list.length > 1 && !found.length) return;
      from = source ?? defaultLoginSource(list, status);
    }
    if (!from) return;
    start.mutate({
      target: next,
      source: from,
      keepInSync: imported ? null : keepInSync,
      announced: notice,
    });
  }

  return {
    status,
    /** Why there is no status. A different computer owns its own logins. */
    unavailable: local ? loginImportFailure(query.error) : remoteFailure,
    reload: () => void query.refetch(),
    imported,
    /** This surface started an action, and its result is still on screen. */
    active: target !== null || operationId !== "" || choosingSites,
    phase,
    busy,
    failure: needsPromptNotice(failure) ? undefined : failure,
    notice,
    target,
    keepInSync,
    setKeepInSync,
    /** The choice of the Chrome profile. It appears only after a click, and only if there is one. */
    sources: found.length > 1 ? found : undefined,
    source,
    chooseSource(id: string) {
      clearResult();
      setChosen(id);
    },
    begin,
    retry: () => (target ? begin(target) : undefined),
    reset,
    sites: {
      open: choosingSites,
      /** The import starts now, and the dialog closes itself. */
      locked: start.isPending,
      items: sources.data?.length === 0 ? [] : siteQuery.data,
      error: loginImportFailure(sources.error ?? siteQuery.error),
      show() {
        reset();
        setChoosingSites(true);
        if (!sources.data?.length) sources.mutate();
      },
      close: reset,
      retry() {
        if (sources.data?.length) void siteQuery.refetch();
        else sources.mutate();
      },
    },
    changing: change.isPending,
    changeFailure,
    dismiss: () => change.mutate({ offer_dismissed: true }, { onSuccess: reset }),
    /** It opens no prompt. Without access to the Chrome key the sync pauses with `key_access`. */
    setSync: (keep_in_sync: boolean) => change.mutate({ keep_in_sync }),
    /** Call it only from a control beside the macOS notice. */
    allowSync: () => change.mutate({ keep_in_sync: true, prompt_announced: true }),
    removal: {
      pending: remove.isPending,
      failure: loginImportFailure(remove.error),
      failed: status?.failed_destinations ?? remove.data?.failed_destinations ?? [],
      run: (onRemoved?: (result: BrowserLoginRemoval) => void) =>
        remove.mutate(undefined, {
          onSuccess(result) {
            reset();
            onRemoved?.(result);
          },
        }),
      clear: () => remove.reset(),
    },
  };
}

export type BrowserLoginImport = ReturnType<typeof useBrowserLoginImport>;
