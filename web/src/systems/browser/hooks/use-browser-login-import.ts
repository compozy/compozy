import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { use, useId, useState } from "react";
import { isAutoComputerId, isRemoteComputerId } from "@/lib/computer-scope";
// The public barrel of the shell loads the apps, and they load this system.
import { OsShellContext } from "@/systems/os/contexts/os-shell-context";
import { browserLoginsApi, type BrowserWindowProof } from "../adapters/browser-logins-api";
import {
  currentLoginBrowser,
  defaultLoginBrowser,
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
import { browserKeys } from "../lib/query-keys";
import { browserLoginQueries, loginImportFailure, operationWaits } from "../lib/query-options";
import type {
  BrowserLoginDestination,
  BrowserLoginImportChange,
  BrowserLoginImportRequest,
  BrowserLoginImportStatus,
  BrowserLoginOperation,
  BrowserLoginRemoval,
  BrowserLoginSource,
  BrowserProfileScope,
} from "../types";

/** One profile of one installed browser. */
interface LoginOrigin {
  browser: string;
  profile: string;
}

interface StartInput {
  target: BrowserLoginImportTarget;
  /** The daemon rejects this field if its status has no list of browsers. It then imports from Chrome. */
  source?: string;
  profile: string;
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
  profile,
  keepInSync,
  announced,
}: StartInput): BrowserLoginImportRequest {
  return {
    source,
    source_profile: profile,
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
  /** The surface shows one sign-in request, and only its own import. */
  forRequest: boolean;
  /** The macOS prompt can open for the browser of this action. */
  needsPrompt: boolean;
  status?: BrowserLoginImportStatus;
}

function importPhase(input: PhaseInput): BrowserLoginImportPhase {
  const { status, failure, result } = input;
  if (input.allowing) return "prompt";
  if (input.starting) return "starting";
  if (input.running) return input.needsPrompt ? "prompt" : "importing";
  if (failure && !needsPromptNotice(failure)) return "failed";
  // The counts of the result arrive with the next status. A request shows no counts, and the status
  // can be older than its result or belong to the import of another surface.
  if (!input.forRequest && status?.state === "importing") return "importing";
  if (result === "done") return "done";
  return input.asksForSource ? "source" : "idle";
}

const busyPhases: ReadonlySet<BrowserLoginImportPhase> = new Set([
  "starting",
  "prompt",
  "importing",
]);

type ReadProof = () => BrowserWindowProof;

interface LoginImportOptions {
  enabled?: boolean;
  interval?: number | false;
}

function useLoginStatus(scope: BrowserProfileScope, options: LoginImportOptions) {
  const { enabled = true, interval = false } = options;
  const local = !isRemoteComputerId(scope.computerId) && !isAutoComputerId(scope.computerId);
  const query = useQuery({
    ...browserLoginQueries.status(scope, interval),
    enabled: enabled && local,
  });
  return {
    current: query.data,
    /** Why there is no status. A different computer owns its own logins. */
    unavailable: local ? loginImportFailure(query.error) : remoteFailure,
    reload: () => void query.refetch(),
  };
}

/**
 * The profiles of one browser of this Mac. Nothing reads them before a click of the operator on this
 * surface. The result of a read that failed ends with the action that `asked` for it.
 */
function useLoginSource(
  scope: BrowserProfileScope,
  status: BrowserLoginImportStatus | undefined,
  browser: string,
  proof: ReadProof,
  asked: boolean
) {
  const client = useQueryClient();
  const surface = useId();
  // Two browsers can both have a profile with the same ID.
  const [chosen, setChosen] = useState<LoginOrigin>();
  const query = useQuery(browserLoginQueries.sources(scope, surface, browser, proof));
  const found: readonly BrowserLoginSource[] = query.data ?? [];
  const settled = asked && !query.isFetching;
  return {
    found,
    /** The operator chooses only if there is more than one. */
    choice: found.length > 1 ? found : undefined,
    id:
      chosen?.browser === browser && found.some(item => item.id === chosen.profile)
        ? chosen.profile
        : defaultLoginSource(found, status, browser),
    choose: (profile: string) => setChosen({ browser, profile }),
    empty: settled && query.data?.length === 0,
    failure: settled ? loginImportFailure(query.error) : undefined,
    loading: query.isFetching,
    /** The operator can select a different browser with the click that reads it. */
    async read(from = browser): Promise<readonly BrowserLoginSource[]> {
      try {
        return await client.fetchQuery(browserLoginQueries.sources(scope, surface, from, proof));
      } catch {
        // The query of this surface keeps the error and shows it.
        return [];
      }
    },
  };
}

/** The dialog that limits an import. The names of the sites stay unknown until it opens. */
function useLoginSites(
  scope: BrowserProfileScope,
  browser: string,
  source: ReturnType<typeof useLoginSource>,
  proof: ReadProof,
  dialog: { open: boolean; opening: number }
) {
  const surface = useId();
  const query = useQuery({
    ...browserLoginQueries.sites(
      scope,
      { surface, opening: dialog.opening },
      { browser, profile: source.id ?? "" },
      proof
    ),
    enabled: dialog.open && source.id !== undefined,
  });
  return {
    items: source.empty ? [] : query.data,
    error: source.failure ?? loginImportFailure(query.error),
    read: () => void (source.found.length ? query.refetch() : source.read()),
  };
}

/** The import that this surface started, and the changes of the current import. */
function useLoginRun(scope: BrowserProfileScope, proof: ReadProof) {
  const client = useQueryClient();
  const key = browserKeys.loginImport(scope);
  const [operationId, setOperationId] = useState("");
  const operation = useQuery(browserLoginQueries.operation(scope, operationId, proof));
  function follow({ operation_id }: BrowserLoginImportStatus) {
    if (operation_id) setOperationId(operation_id);
  }
  const start = useMutation({
    mutationFn: (input: StartInput) => browserLoginsApi.start(scope, startBody(input), proof()),
    onSuccess(next) {
      client.setQueryData(key, next);
      follow(next);
    },
    onError: () => client.invalidateQueries({ queryKey: key, exact: true }),
  });
  const change = useMutation({
    mutationFn: (body: BrowserLoginImportChange) => browserLoginsApi.change(scope, body, proof()),
    onSuccess(next) {
      client.setQueryData(key, next);
      follow(next);
    },
    onError: () => client.invalidateQueries({ queryKey: key, exact: true }),
  });
  const running = operationId !== "" && operationWaits(operation.data?.result, operation.error);
  return {
    start: start.mutate,
    starting: start.isPending,
    change: change.mutate,
    changing: change.isPending,
    /** **Allow sync** opens the macOS prompt. No other change does. */
    allowing: change.isPending && change.variables.prompt_announced === true,
    changeFailure: loginImportFailure(change.error),
    known: operationId !== "",
    running,
    result: operation.data?.result,
    failure:
      loginImportFailure(start.error) ??
      (running ? undefined : (operation.data?.error ?? loginImportFailure(operation.error))),
    clear() {
      start.reset();
      setOperationId("");
    },
  };
}

function holds(list: readonly BrowserLoginDestination[], jar: BrowserLoginDestination) {
  return list.some(
    item => item.browser_profile === jar.browser_profile && item.runtime === jar.runtime
  );
}

function useLoginRemoval(
  scope: BrowserProfileScope,
  status: BrowserLoginImportStatus | undefined,
  proof: ReadProof
) {
  const client = useQueryClient();
  const onSettled = () =>
    client.invalidateQueries({ queryKey: browserKeys.loginImport(scope), exact: true });
  const remove = useMutation({
    mutationFn: () => browserLoginsApi.remove(scope, proof()),
    onSettled,
  });
  const retry = useMutation({
    mutationFn: () => browserLoginsApi.finishRemoval(scope, proof()),
    onSettled,
  });
  const removing = status?.removing_destinations ?? [];
  const failed = status?.failed_destinations ?? [];
  return {
    pending: remove.isPending,
    failure: loginImportFailure(remove.error),
    /** The browser refused the removal here. */
    failed,
    /** The removal happens here before the next page loads. */
    open: removing.filter(jar => !holds(failed, jar)),
    run(onRemoved?: (result: BrowserLoginRemoval) => void) {
      // The answer of an earlier retry says nothing about the removal that starts now.
      retry.reset();
      remove.mutate(undefined, { onSuccess: onRemoved });
    },
    clear: () => remove.reset(),
    /** It changes only the open removals, so a later import and its sync stay. */
    retry: {
      pending: retry.isPending,
      failure: loginImportFailure(retry.error),
      /** Without an open page the last retry could not reach the browser. It limits no other list. */
      unreached: removing.filter(jar => holds(retry.data?.waiting_destinations ?? [], jar)),
      run: (onAnswer: (result: BrowserLoginRemoval) => void) =>
        retry.mutate(undefined, { onSuccess: onAnswer }),
    },
  };
}

/** The operator reads the notice before each click that can open the macOS prompt. */
function needsNotice(
  needsPrompt: boolean,
  failure: BrowserLoginImportFailure | undefined,
  changeFailure: BrowserLoginImportFailure | undefined
) {
  return (
    needsPrompt ||
    needsPromptNotice(failure) ||
    needsPromptNotice(changeFailure) ||
    promptWasDenied(failure)
  );
}

/**
 * The browser that the next import on this surface reads. After an import, only the dialog can select a
 * different one, because every other action continues the current import.
 */
function useLoginBrowser(status: BrowserLoginImportStatus | undefined, fixed: boolean) {
  const [chosen, setChosen] = useState<string>();
  const installed = status?.sources ?? [];
  const selected = installed.find(item => item.id === chosen)?.id;
  const id = fixed ? currentLoginBrowser(status) : (selected ?? defaultLoginBrowser(status));
  return {
    id,
    choice: !fixed && installed.length > 1 ? installed.map(item => item.id) : undefined,
    choose: setChosen,
    needsPrompt:
      (installed.find(item => item.id === id)?.needs_macos_prompt ?? status?.needs_macos_prompt) ===
      true,
  };
}

/**
 * The import of the browser logins of one CompozyOS profile: its status, and the one action that this
 * surface started. Each surface has its own action, so a surface never shows the result of another.
 */
export function useBrowserLoginImport(
  scope: BrowserProfileScope,
  { enabled = true, interval }: LoginImportOptions = {}
) {
  const [target, setTarget] = useState<BrowserLoginImportTarget | null>(null);
  const [sitesOpen, setSitesOpen] = useState(false);
  const [sitesOpening, setSitesOpening] = useState(0);
  const [keepInSync, setKeepInSync] = useState(true);
  const proof = useWindowProof();
  const run = useLoginRun(scope, proof);
  const asked = target !== null || sitesOpen;
  const active = asked || run.known;
  const {
    current: status,
    unavailable,
    reload,
  } = useLoginStatus(scope, {
    interval,
    // The offer can end before the action that it started, and the action still needs the status.
    enabled: enabled || active,
  });
  const imported = hasLoginImport(status);
  const browser = useLoginBrowser(status, imported && !sitesOpen && target?.kind !== "sites");
  const source = useLoginSource(scope, status, browser.id, proof, asked);
  const sites = useLoginSites(scope, browser.id, source, proof, {
    open: sitesOpen,
    opening: sitesOpening,
  });
  const removal = useLoginRemoval(scope, status, proof);

  const starting = run.starting || source.loading;
  const failure =
    run.failure ?? source.failure ?? (target && source.empty ? emptyLoginSource : undefined);
  const phase = importPhase({
    starting,
    running: run.running,
    allowing: run.allowing,
    result: run.result,
    failure,
    asksForSource: target !== null && source.choice !== undefined && !run.known,
    forRequest: target?.kind === "request",
    needsPrompt: browser.needsPrompt,
    status,
  });
  const notice = needsNotice(browser.needsPrompt, failure, run.changeFailure);

  const named = (id: string) => (status?.sources ? id : undefined);

  function reset() {
    run.clear();
    setTarget(null);
    setSitesOpen(false);
  }

  /** Nothing if the browser has no profile, or if the operator must choose between several first. */
  async function profileOf(next: BrowserLoginImportTarget) {
    const continues = imported && next.kind !== "sites" && status?.source === browser.id;
    const current = continues ? status?.source_profile?.id : undefined;
    if (current || source.id) return current ?? source.id;
    const found = await source.read();
    return found.length === 1 ? found[0]?.id : undefined;
  }
  async function begin(next: BrowserLoginImportTarget) {
    // The daemon refuses an import while another surface runs one.
    if (starting || run.running || run.changing) return;
    run.clear();
    setTarget(next);
    const profile = await profileOf(next);
    if (!profile) return;
    run.start(
      {
        target: next,
        source: named(browser.id),
        profile,
        keepInSync: imported ? null : keepInSync,
        announced: notice,
      },
      { onSuccess: () => setSitesOpen(false) }
    );
  }

  return {
    status,
    unavailable,
    reload,
    imported,
    /** This surface started an action, and its result is still on screen. */
    active,
    phase,
    busy: busyPhases.has(phase),
    failure: needsPromptNotice(failure) ? undefined : failure,
    notice,
    target,
    keepInSync,
    setKeepInSync,
    /** The browser that the next import reads. */
    browser: browser.id,
    /** The choice of the browser. It appears only if there is one. */
    browsers: browser.choice,
    chooseBrowser(id: string) {
      run.clear();
      browser.choose(id);
      // The dialog shows the sites at once. The card waits for the next click.
      if (sitesOpen) void source.read(id);
    },
    /** The choice of the profile in that browser. It appears only after a click, and only if there is one. */
    sources: source.choice,
    source: source.id,
    chooseSource(id: string) {
      run.clear();
      source.choose(id);
    },
    begin,
    retry: () => (target ? begin(target) : undefined),
    sites: {
      open: sitesOpen,
      /** The import starts now, and the dialog closes itself. */
      locked: run.starting,
      items: sites.items,
      error: sites.error,
      show() {
        // Each opening starts with the current import. A choice from a dialog that was cancelled ends.
        const origin = imported ? defaultLoginBrowser(status) : browser.id;
        reset();
        browser.choose(origin);
        setSitesOpening(count => count + 1);
        setSitesOpen(true);
        if (origin !== browser.id || !source.found.length) void source.read(origin);
      },
      close: reset,
      retry: sites.read,
    },
    changing: run.changing,
    changeFailure: run.changeFailure,
    dismiss: () => run.change({ offer_dismissed: true }, { onSuccess: reset }),
    /** It opens no prompt. Without access to the key of the browser the sync pauses with `key_access`. */
    setSync: (keep_in_sync: boolean) => run.change({ keep_in_sync }),
    /** Call it only from a control beside the macOS notice for the browser of the current import. */
    allowSync: () =>
      run.change({
        keep_in_sync: true,
        prompt_announced: true,
        source: named(currentLoginBrowser(status)),
      }),
    removal: {
      ...removal,
      run: (onRemoved?: (result: BrowserLoginRemoval) => void) =>
        removal.run(result => {
          reset();
          onRemoved?.(result);
        }),
    },
  };
}

export type BrowserLoginImport = ReturnType<typeof useBrowserLoginImport>;
