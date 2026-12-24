import type { OperationRequestBody as Body, OperationResponse as Result } from "@/lib/api-contract";
import { isRemoteComputerId } from "@/lib/computer-scope";
import type {
  BrowserScope,
  BrowserProfileScope,
  BrowserFacetFilters,
  BrowserDialogAnswer,
  BrowserThumbnailWidth,
  BrowserViewport,
  BrowserJournalFilters,
  BrowserLogFilters,
  BrowserTabFilters,
  BrowserTab,
  BrowserTabPage,
} from "../types";
import { browserHomeApi, readBrowserTab, readBrowserTabPage } from "./browser-home-api";
import { binary, BrowserApiError, json, segment } from "./browser-http";

const tab = (id: string) => "/browsers/" + segment(id);
const profile = (id: string) => "/api/browser-profiles/" + segment(id);
const annotation = (tabId: string, id: string) => tab(tabId) + "/annotations/" + segment(id);
const login = (tabId: string, id: string) => tab(tabId) + "/login-requests/" + segment(id);

function openRequestRefused(scope: BrowserScope, error: unknown) {
  return (
    isRemoteComputerId(scope.computerId) &&
    error instanceof BrowserApiError &&
    error.code === "invalid_request"
  );
}

export const browserApi = {
  ...browserHomeApi,
  status(scope: BrowserProfileScope, signal?: AbortSignal) {
    return json<Result<"browserStatus", 200>>(scope, "/api/browser/engine", {
      signal,
    });
  },
  install(scope: BrowserProfileScope, signal?: AbortSignal) {
    return json<Result<"browserInstall", 200> | Result<"browserInstall", 202>>(
      scope,
      "/api/browser/engine/install",
      { method: "POST", body: {}, signal }
    );
  },
  importSources(scope: BrowserProfileScope, signal?: AbortSignal) {
    return json<Result<"browserImportSources", 200>>(scope, "/api/browser/import-sources", {
      signal,
    });
  },
  relayTicket(scope: BrowserScope, body: Body<"browserRelayTicket">, signal?: AbortSignal) {
    return json<Result<"browserRelayTicket", 200>>(scope, "/api/browser/desktop-relay/ticket", {
      method: "POST",
      body,
      signal,
    });
  },
  async servers(scope: BrowserScope, signal?: AbortSignal) {
    const page = (cursor?: string) =>
      json<Result<"browserServers", 200>>(scope, "/browser-servers", {
        signal,
        params: { cursor },
      });
    const first = await page();
    if (scope.workspaceId !== "global" || !first.next_cursor) return first;
    const servers = [...first.servers];
    let cursor: string | undefined = first.next_cursor;
    while (cursor) {
      const more = await page(cursor);
      servers.push(...more.servers);
      cursor = more.next_cursor;
    }
    return { ...first, servers, next_cursor: "" };
  },
  async list(scope: BrowserScope, filters: BrowserTabFilters = {}, signal?: AbortSignal) {
    return readBrowserTabPage(
      await json<BrowserTabPage>(scope, "/browsers", { params: filters, signal })
    );
  },
  /** Opens a tab that shows its page while the page loads. */
  async open(scope: BrowserScope, body: Body<"browserOpen">, signal?: AbortSignal) {
    const send = (request: Body<"browserOpen">) =>
      json<Result<"browserOpen", 200> | Result<"browserOpen", 202>>(scope, "/browsers", {
        method: "POST",
        body: request,
        signal,
      });
    try {
      return await send({ ...body, readiness: "none" });
    } catch (error) {
      // A remote computer from before v0.8.18 refuses `readiness`, and it opens no tab.
      // Remove this fallback in v0.8.19.
      if (!openRequestRefused(scope, error)) throw error;
      return send(body);
    }
  },
  get(scope: BrowserScope, tabId: string, signal?: AbortSignal) {
    // Chromium holds a second read of one URL in its HTTP cache until the first read ends. The read
    // that wakes a page of the desktop app ends only after a second read mounts the page.
    return json<BrowserTab>(scope, tab(tabId), { signal, cache: "no-store" }).then(readBrowserTab);
  },
  navigate(
    scope: BrowserScope,
    tabId: string,
    body: Body<"browserNavigate">,
    signal?: AbortSignal
  ) {
    return json<Result<"browserNavigate", 200>>(scope, tab(tabId) + "/navigate", {
      method: "POST",
      body,
      signal,
    });
  },
  control(scope: BrowserScope, tabId: string, body: Body<"browserControl">, signal?: AbortSignal) {
    return json<Result<"browserControl", 200>>(scope, tab(tabId) + "/control", {
      method: "POST",
      body,
      signal,
    });
  },
  /** Trusts the certificate of one failed page. Only the operator can decide. */
  trustCertificate(scope: BrowserScope, tabId: string, challengeId: string, signal?: AbortSignal) {
    const body: Body<"browserTrustCertificate"> = { challenge_id: challengeId };
    return json<Result<"browserTrustCertificate", 200>>(scope, tab(tabId) + "/certificate-trust", {
      method: "POST",
      body,
      signal,
    });
  },
  runtime(scope: BrowserScope, tabId: string, body: Body<"browserRuntime">, signal?: AbortSignal) {
    return json<Result<"browserRuntime", 200>>(scope, tab(tabId) + "/runtime", {
      method: "POST",
      body,
      signal,
    });
  },
  act(scope: BrowserScope, tabId: string, body: Body<"browserAct">, signal?: AbortSignal) {
    return json<Result<"browserAct", 200>>(scope, tab(tabId) + "/act", {
      method: "POST",
      body,
      signal,
    });
  },
  snapshot(
    scope: BrowserScope,
    tabId: string,
    body: Body<"browserSnapshot">,
    signal?: AbortSignal
  ) {
    return json<Result<"browserSnapshot", 200>>(scope, tab(tabId) + "/snapshot", {
      method: "POST",
      body,
      signal,
    });
  },
  wait(scope: BrowserScope, tabId: string, body: Body<"browserWait">, signal?: AbortSignal) {
    return json<Result<"browserWait", 200>>(scope, tab(tabId) + "/wait", {
      method: "POST",
      body,
      signal,
    });
  },
  find(scope: BrowserScope, tabId: string, body: Body<"browserFind">, signal?: AbortSignal) {
    return json<Result<"browserFind", 200>>(scope, tab(tabId) + "/find", {
      method: "POST",
      body,
      signal,
    });
  },
  evaluate(
    scope: BrowserScope,
    tabId: string,
    body: Body<"browserEvaluate">,
    signal?: AbortSignal
  ) {
    return json<Result<"browserEvaluate", 200>>(scope, tab(tabId) + "/evaluate", {
      method: "POST",
      body,
      signal,
    });
  },
  resize(scope: BrowserScope, tabId: string, viewport: BrowserViewport, signal?: AbortSignal) {
    return json<Result<"browserAct", 200>>(scope, tab(tabId) + "/act", {
      method: "POST",
      body: { action: "resize", viewport },
      signal,
    });
  },
  attachTicket(
    scope: BrowserScope,
    tabId: string,
    body: Body<"browserAttachTicket">,
    signal?: AbortSignal
  ) {
    return json<Result<"browserAttachTicket", 200>>(scope, tab(tabId) + "/attach-ticket", {
      method: "POST",
      body,
      signal,
    });
  },
  screenshot(scope: BrowserScope, tabId: string, signal?: AbortSignal) {
    return json<Result<"browserSaveScreenshot", 200>>(scope, tab(tabId) + "/screenshot", {
      method: "POST",
      body: {},
      signal,
    });
  },
  logs(scope: BrowserScope, tabId: string, filters: BrowserLogFilters = {}, signal?: AbortSignal) {
    return json<Result<"browserLogs", 200>>(scope, tab(tabId) + "/logs", {
      params: filters,
      signal,
    });
  },
  profiles(scope: BrowserProfileScope, signal?: AbortSignal) {
    return json<Result<"browserProfiles", 200>>(scope, "/api/browser-profiles", { signal });
  },
  createProfile(
    scope: BrowserProfileScope,
    body: Body<"browserProfileCreate">,
    signal?: AbortSignal
  ) {
    return json<Result<"browserProfileCreate", 200>>(scope, "/api/browser-profiles", {
      method: "POST",
      body,
      signal,
    });
  },
  previewProfileClear(scope: BrowserProfileScope, id: string, signal?: AbortSignal) {
    return json<Result<"browserProfileClearPreview", 200>>(scope, profile(id) + "/clear-preview", {
      signal,
    });
  },
  clearProfile(scope: BrowserProfileScope, id: string, signal?: AbortSignal) {
    return json<Result<"browserProfileClear", 200>>(scope, profile(id) + "/clear", {
      method: "POST",
      body: {},
      signal,
    });
  },
  deleteProfile(scope: BrowserProfileScope, id: string, signal?: AbortSignal) {
    return json<Result<"browserProfileDelete", 200>>(scope, profile(id), {
      method: "DELETE",
      signal,
    });
  },
  importCookies(
    scope: BrowserProfileScope,
    id: string,
    body: Body<"browserProfileImport">,
    signal?: AbortSignal
  ) {
    return json<Result<"browserProfileImport", 200>>(scope, profile(id) + "/cookies/import", {
      method: "POST",
      body,
      signal,
    });
  },
  importBatch(
    scope: BrowserProfileScope,
    id: string,
    body: Body<"browserCookieBatch">,
    signal?: AbortSignal
  ) {
    return json<Result<"browserCookieBatch", 200>>(scope, profile(id) + "/cookies/import-batch", {
      method: "POST",
      body,
      signal,
    });
  },
  vaultPolicies(scope: BrowserProfileScope, signal?: AbortSignal) {
    return json<Result<"browserVaultPolicies", 200>>(scope, "/api/browser-vault-policies", {
      signal,
    });
  },
  putVaultPolicy(scope: BrowserProfileScope, body: Body<"browserVaultPut">, signal?: AbortSignal) {
    return json<Result<"browserVaultPut", 200>>(scope, "/api/browser-vault-policies", {
      method: "PUT",
      body,
      signal,
    });
  },
  deleteVaultPolicy(scope: BrowserProfileScope, ref: string, signal?: AbortSignal) {
    return json<Result<"browserVaultDelete", 200>>(scope, "/api/browser-vault-policies", {
      method: "DELETE",
      params: { ref },
      signal,
    });
  },
  startAnnotation(scope: BrowserScope, tabId: string, signal?: AbortSignal) {
    return json<Result<"browserAnnotationStart", 200>>(scope, tab(tabId) + "/annotations/start", {
      method: "POST",
      body: {},
      signal,
    });
  },
  pick(scope: BrowserScope, tabId: string, body: Body<"browserPick">, signal?: AbortSignal) {
    return json<Result<"browserPick", 200>>(scope, tab(tabId) + "/pick", {
      method: "POST",
      body,
      signal,
    });
  },
  previewStyle(
    scope: BrowserScope,
    tabId: string,
    sid: string,
    body: Body<"browserStylePreview">,
    signal?: AbortSignal
  ) {
    return json<Result<"browserStylePreview", 200>>(
      scope,
      annotation(tabId, sid) + "/style-preview",
      { method: "POST", body, signal }
    );
  },
  commitAnnotation(
    scope: BrowserScope,
    tabId: string,
    sid: string,
    body: Body<"browserAnnotationCommit">,
    signal?: AbortSignal
  ) {
    return json<Result<"browserAnnotationCommit", 200>>(scope, annotation(tabId, sid) + "/commit", {
      method: "POST",
      body,
      signal,
    });
  },
  cancelAnnotation(scope: BrowserScope, tabId: string, sid: string, signal?: AbortSignal) {
    return json<Result<"browserAnnotationCancel", 200>>(scope, annotation(tabId, sid), {
      method: "DELETE",
      signal,
    });
  },
  requestLogin(
    scope: BrowserScope,
    tabId: string,
    body: Body<"browserRequestLogin">,
    signal?: AbortSignal
  ) {
    return json<Result<"browserRequestLogin", 200>>(scope, tab(tabId) + "/login-requests", {
      method: "POST",
      body,
      signal,
    });
  },
  getLogin(scope: BrowserScope, tabId: string, id: string, signal?: AbortSignal) {
    return json<Result<"browserLoginGet", 200>>(scope, login(tabId, id), { signal });
  },
  resolveLogin(
    scope: BrowserScope,
    tabId: string,
    id: string,
    body: Body<"browserLoginResolve">,
    signal?: AbortSignal
  ) {
    return json<Result<"browserLoginResolve", 200>>(scope, login(tabId, id) + "/resolve", {
      method: "POST",
      body,
      signal,
    });
  },
  ackLogin(scope: BrowserScope, tabId: string, id: string, signal?: AbortSignal) {
    return json<Result<"browserLoginAck", 200>>(scope, login(tabId, id) + "/ack", {
      method: "POST",
      body: {},
      signal,
    });
  },
  async facets(scope: BrowserScope, filters: BrowserFacetFilters = {}, signal?: AbortSignal) {
    const facets = await json<Result<"browserJournalFacets", 200>>(
      scope,
      "/browser-journal/facets",
      {
        params: filters,
        signal,
      }
    );
    return { ...facets, outcomes: facets.outcomes ?? [] };
  },
  recentVisits(scope: BrowserProfileScope, signal?: AbortSignal) {
    return json<Result<"browserRecentVisits", 200>>(scope, "/api/browser-journal/recent-visits", {
      signal,
    });
  },
  journal(
    scope: BrowserScope,
    filters: BrowserJournalFilters & { cursor?: string } = {},
    signal?: AbortSignal
  ) {
    return json<Result<"browserJournalList", 200>>(scope, "/browser-journal", {
      params: filters,
      signal,
    });
  },
  async getVaultPolicy(scope: BrowserScope, ref: string, signal?: AbortSignal) {
    const { policies } = await browserApi.vaultPolicies(scope, signal);
    return policies.find(policy => policy.ref === ref) ?? null;
  },
  async listLoginRequests(scope: BrowserScope, tabs: readonly BrowserTab[], signal?: AbortSignal) {
    const requests = tabs.flatMap(t =>
      t.control.login_req_id
        ? [browserApi.getLogin(scope, t.tab_id, t.control.login_req_id, signal)]
        : []
    );
    return Promise.all(requests);
  },
  answerDialog(
    scope: BrowserScope,
    tabId: string,
    dialog: BrowserDialogAnswer,
    signal?: AbortSignal
  ) {
    return browserApi.act(scope, tabId, { action: "dialog", dialog }, signal);
  },
  uploads(
    scope: BrowserScope,
    tabId: string,
    chooserId: string,
    files: readonly File[],
    signal?: AbortSignal,
    documentGen?: number
  ) {
    const body = new FormData();
    body.set("chooser_id", chooserId);
    for (const file of files) body.append("files", file);
    return json<Result<"browserUploads", 200>>(scope, tab(tabId) + "/uploads", {
      params: { document_gen: documentGen },
      method: "POST",
      body,
      signal,
    });
  },
  downloads(scope: BrowserScope, tabId: string, signal?: AbortSignal) {
    return json<Result<"browserDownloads", 200>>(scope, tab(tabId) + "/downloads", { signal });
  },
  dismissDownload(scope: BrowserScope, tabId: string, id: string, signal?: AbortSignal) {
    return json<Result<"browserDownloadDismiss", 200>>(
      scope,
      tab(tabId) + "/downloads/" + segment(id) + "/dismiss",
      {
        method: "POST",
        body: {},
        signal,
      }
    );
  },
  thumbnail(scope: BrowserScope, id: string, width: BrowserThumbnailWidth, signal?: AbortSignal) {
    return binary(scope, "/browser-artifacts/" + segment(id), { params: { w: width }, signal });
  },
  artifact(scope: BrowserScope, id: string, signal?: AbortSignal) {
    return binary(scope, "/browser-artifacts/" + segment(id), { signal });
  },
  download(scope: BrowserScope, tabId: string, id: string, signal?: AbortSignal) {
    return binary(scope, tab(tabId) + "/downloads/" + segment(id), { signal });
  },
  pdf(scope: BrowserScope, tabId: string, docId: string, signal?: AbortSignal) {
    return binary(scope, tab(tabId) + "/pdf", { params: { doc_id: docId }, signal });
  },
  exportJournal(
    scope: BrowserScope,
    filters: BrowserJournalFilters,
    format: "markdown-zip" | "json-zip",
    signal?: AbortSignal
  ) {
    return binary(scope, "/browser-journal/export", { params: { ...filters, format }, signal });
  },
};
