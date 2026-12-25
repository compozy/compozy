import type { OperationResponse as Result } from "@/lib/api-contract";
import type {
  BrowserLoginImportChange,
  BrowserLoginImportRequest,
  BrowserLoginImportStatus,
  BrowserLoginOperation,
  BrowserLoginRemoval,
  BrowserProfileScope,
} from "../types";
import { json, segment } from "./browser-http";

/** The headers that name the registered window of the app. Only such a window can start an import. */
export type BrowserWindowProof = Record<string, string>;

const root = "/api/browser/logins";

export const browserLoginsApi = {
  status(scope: BrowserProfileScope, signal?: AbortSignal) {
    return json<BrowserLoginImportStatus>(scope, root, { signal });
  },
  /** Reads the names of the profiles of a browser. Call it only after a click of the operator. */
  async sources(
    scope: BrowserProfileScope,
    browser: string,
    headers: BrowserWindowProof,
    signal?: AbortSignal
  ) {
    const { source_profiles } = await json<Result<"browserLoginImportSourceProfiles", 200>>(
      scope,
      root + "/source-profiles",
      { method: "POST", params: { source: browser }, headers, signal }
    );
    return source_profiles;
  },
  async sites(
    scope: BrowserProfileScope,
    source: { browser: string; profile: string },
    headers: BrowserWindowProof,
    signal?: AbortSignal
  ) {
    const { sites } = await json<Result<"browserLoginImportSites", 200>>(scope, root + "/sites", {
      params: { source: source.browser, source_profile: source.profile },
      headers,
      signal,
    });
    return sites;
  },
  start(scope: BrowserProfileScope, body: BrowserLoginImportRequest, headers: BrowserWindowProof) {
    return json<BrowserLoginImportStatus>(scope, root + "/import", {
      method: "POST",
      body,
      headers,
    });
  },
  operation(
    scope: BrowserProfileScope,
    id: string,
    headers: BrowserWindowProof,
    signal?: AbortSignal
  ) {
    return json<BrowserLoginOperation>(scope, root + "/operations/" + segment(id), {
      headers,
      signal,
    });
  },
  change(scope: BrowserProfileScope, body: BrowserLoginImportChange, headers: BrowserWindowProof) {
    return json<BrowserLoginImportStatus>(scope, root, { method: "PATCH", body, headers });
  },
  remove(scope: BrowserProfileScope, headers: BrowserWindowProof) {
    return json<BrowserLoginRemoval>(scope, root, { method: "DELETE", headers });
  },
  /** Finishes only the removals that are still open. An import that came later stays. */
  finishRemoval(scope: BrowserProfileScope, headers: BrowserWindowProof) {
    return json<BrowserLoginRemoval>(scope, root, {
      method: "DELETE",
      params: { outstanding: true },
      headers,
    });
  },
};
