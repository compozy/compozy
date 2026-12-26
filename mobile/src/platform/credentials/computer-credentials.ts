import type { components } from "@compozy/client";

import { isSuspended } from "@/data/api-error";
import { jsonPost, withQuery, type ComputerCalls } from "@/data/computer-calls";
import type { ComputersApi } from "@/data/data-source";
import type {
  CredentialComputer,
  CredentialGrant,
  CredentialRequest,
  CredentialsApi,
} from "@/data/credentials";
import type { SessionsApi, StreamHandle } from "@/data/sessions";
import type { ComputerSnapshot } from "@/data/types";
import { computerListAccess } from "@/features/sessions/list/session-list-model";
import { pacedRuns } from "@/lib/paced-runs";

import { ApprovalDevice, type ApprovalDeviceDeps } from "./approval-device";

type Schemas = components["schemas"];

/** While a change stream is down, this time also starts a new one. */
export const CREDENTIAL_WATCH_MS = 4_000;
/** One turn can change a session many times in a second. One report covers them. */
const CHANGE_DELAY_MS = 300;
const REPORT_GAP_MS = 2_000;
/** The largest page that the computer gives. */
const PAGE_LIMIT = "200";
const OPEN_GRANTS = new Set(["active", "claimed"]);

export interface ComputerCredentialsDeps extends ApprovalDeviceDeps {
  computers: Pick<ComputersApi, "onChange"> & {
    current(): ComputerSnapshot[];
    canApproveCredentials(computerId: string): boolean;
  };
  sessions: Pick<SessionsApi, "watchList">;
}

const requestPath = (requestId: string) =>
  `/api/credentials/requests/${encodeURIComponent(requestId)}`;

/** Requests, access and devices for 1Password items, over the calls to each computer. */
export function createComputerCredentialsApi(deps: ComputerCredentialsDeps): CredentialsApi {
  const { calls, computers, sessions } = deps;
  const device = new ApprovalDevice(deps);

  function known(): CredentialComputer[] {
    return computers.current().flatMap(snapshot => {
      const { id, name } = snapshot.computer;
      const online = computerListAccess(snapshot) === "live";
      const supported = computers.canApproveCredentials(id);
      // An old computer that is offline can have a new version when it is back.
      return online || supported ? [{ id, name, online, supported }] : [];
    });
  }

  /** Reads every page. `visit` gets each one. */
  async function pages<T extends { next_cursor: string }>(
    computerId: string,
    path: string,
    visit: (page: T, first: boolean) => void
  ): Promise<void> {
    let cursor = "";
    do {
      const query = { all_profiles: "true", limit: PAGE_LIMIT, ...(cursor && { cursor }) };
      const page = await calls.read<T>(computerId, withQuery(path, query));
      visit(page, cursor === "");
      cursor = page.next_cursor;
    } while (cursor);
  }

  async function send(computerId: string, path: string, body: unknown): Promise<CredentialRequest> {
    const answer = await calls.read<Schemas["CredentialRequestResponse"]>(
      computerId,
      path,
      jsonPost(body)
    );
    return answer.request;
  }

  function watch(onChange: (computerId: string) => void): () => void {
    const streams = new Map<string, StreamHandle>();
    /** The computers of the last look, to report one that came, left or changed. */
    let seen = new Map<string, string>();
    const changed = new Set<string>();
    const reports = pacedRuns(
      () => {
        const ids = [...changed];
        changed.clear();
        for (const id of ids) onChange(id);
      },
      { delayMs: CHANGE_DELAY_MS, intervalMs: REPORT_GAP_MS }
    );
    const report = (computerId: string) => {
      changed.add(computerId);
      reports.request();
    };

    const open = (computerId: string) => {
      const drop = () => {
        if (streams.get(computerId) !== handle) return;
        streams.delete(computerId);
        handle.close();
      };
      const handle: StreamHandle = sessions.watchList(computerId, {
        onEvent: ({ activityOnly }) => {
          // The progress of a turn neither opens nor closes a request.
          if (!activityOnly) report(computerId);
        },
        onError: error => {
          if (!isSuspended(error)) drop();
        },
        onClose: drop,
      });
      streams.set(computerId, handle);
      // The new stream does not repeat the changes that came before it.
      report(computerId);
    };

    const sync = () => {
      const now = known();
      const next = new Map(now.map(computer => [computer.id, JSON.stringify(computer)]));
      for (const id of new Set([...seen.keys(), ...next.keys()])) {
        if (seen.get(id) !== next.get(id)) report(id);
      }
      seen = next;
      const live = new Set(
        now.filter(({ online, supported }) => online && supported).map(({ id }) => id)
      );
      for (const [id, stream] of streams) {
        if (live.has(id)) continue;
        streams.delete(id);
        stream.close();
      }
      for (const id of live) if (!streams.has(id)) open(id);
    };

    sync();
    const stopChanges = computers.onChange(sync);
    const timer = setInterval(sync, CREDENTIAL_WATCH_MS);
    return () => {
      stopChanges();
      clearInterval(timer);
      reports.cancel();
      for (const stream of streams.values()) stream.close();
      streams.clear();
    };
  }

  return {
    computers: known,
    watch,

    async requests(computerId) {
      const requests = new Map<string, CredentialRequest>();
      let recent: CredentialRequest[] = [];
      await pages<Schemas["CredentialRequestsResponse"]>(
        computerId,
        "/api/credentials/requests",
        (page, first) => {
          for (const request of page.requests) requests.set(request.request_id, request);
          if (first) recent = page.recent;
        }
      );
      return { requests: [...requests.values()], recent };
    },

    async request(computerId, requestId) {
      const path = requestPath(requestId);
      return (await calls.read<Schemas["CredentialRequestResponse"]>(computerId, path)).request;
    },

    sign: (computerId, input, text) => device.sign(computerId, input, text),
    approve: (computerId, requestId, jws) =>
      send(computerId, `${requestPath(requestId)}/approve`, { proof: { jws } }),
    deny: (computerId, requestId) => send(computerId, `${requestPath(requestId)}/deny`, {}),

    async grants(computerId) {
      const grants = new Map<string, CredentialGrant>();
      await pages<Schemas["CredentialGrantsResponse"]>(
        computerId,
        "/api/credentials/grants",
        page => {
          for (const grant of page.grants) {
            if (OPEN_GRANTS.has(grant.state)) grants.set(grant.grant_id, grant);
          }
        }
      );
      return [...grants.values()];
    },

    async revoke(computerId, grantId) {
      const path = `/api/credentials/grants/${encodeURIComponent(grantId)}`;
      await calls.call(computerId, path, { method: "DELETE" });
    },

    pendingDevices: computerId => device.pendingDevices(computerId),
    confirmDevice: (computerId, pending, text) => device.confirmDevice(computerId, pending, text),
    refuseDevice: (computerId, keyId) => device.remove(computerId, keyId),
    phone: computerId => device.status(computerId),
    setUp: (computerId, text) => device.setUp(computerId, text),
    turnOff: computerId => device.turnOff(computerId),
  };
}
