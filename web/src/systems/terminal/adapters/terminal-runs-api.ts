import { clientID, daemonFetch, type ComputerId } from "@/lib/api-client";

import { terminalResponseSchema } from "../lib/terminal-contract-schema";
import type {
  TerminalInfo,
  TerminalProfileScopeParams,
  TerminalRestartableRequest,
} from "../types";
import {
  parseTerminalResponse,
  readTerminalBody,
  terminalResourceURL,
  terminalResponseError,
  terminalScopeQuery,
  withTerminalQuery,
} from "./terminal-api-http";

/** Starts an ended terminal again. `run` is the run that the person saw end. */
export async function runTerminalAgain(
  workspaceId: string,
  terminalId: string,
  run: number,
  scope: TerminalProfileScopeParams,
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<TerminalInfo> {
  const url = terminalResourceURL(workspaceId, terminalId, "/run-again", computerId);
  const payload = await parseTerminalResponse(
    withTerminalQuery(url, terminalScopeQuery({ profile: scope.profile })),
    terminalResponseSchema,
    { method: "POST", body: JSON.stringify({ run }), signal }
  );
  return payload.terminal;
}

/** Sets whether CompozyOS starts the command again after a restart, for the run that the person saw. */
export async function setTerminalRestartable(
  workspaceId: string,
  terminalId: string,
  change: TerminalRestartableRequest,
  scope: TerminalProfileScopeParams,
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<TerminalInfo> {
  const url = terminalResourceURL(workspaceId, terminalId, "", computerId);
  const payload = await parseTerminalResponse(
    withTerminalQuery(url, terminalScopeQuery({ profile: scope.profile })),
    terminalResponseSchema,
    { method: "PATCH", body: JSON.stringify(change), signal }
  );
  return payload.terminal;
}

/** Deletes the record of an ended terminal, with its saved output. */
export async function dismissTerminalRecord(
  workspaceId: string,
  terminalId: string,
  run: number,
  scope: TerminalProfileScopeParams,
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<void> {
  const query = terminalScopeQuery({ profile: scope.profile });
  query.set("run", String(run));
  const url = terminalResourceURL(workspaceId, terminalId, "/record", computerId);
  const response = await daemonFetch(withTerminalQuery(url, query), {
    method: "DELETE",
    signal,
    headers: { "X-Compozy-Client-ID": clientID },
  });
  if (!response.ok) throw terminalResponseError(response, await readTerminalBody(response));
}
