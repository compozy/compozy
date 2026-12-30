import type { components } from "@compozy/client";

import { ComputerApiError, toComputerApiError } from "@/data/api-error";
import { jsonPost, type ComputerCalls } from "@/data/computer-calls";
import type { Approval, HeldActionsApi, Operation, HeldAction } from "@/data/held-actions";

type Schema = components["schemas"];
const approvals = "/api/tools/approvals";
const instances = "/api/agent-instances";
const unavailable = () => new ComputerApiError({ status: 404 });

export function computerHeldActions(calls: ComputerCalls): HeldActionsApi {
  async function operations(id: string) {
    const data = await calls.read<Schema["AgentInstanceOperationsResponse"]>(
      id,
      instances + "/@all/operations?state=uncertain"
    );
    return data.operations ?? [];
  }
  async function current(id: string, requestId: string): Promise<HeldAction> {
    const approval = await calls.read<Approval>(
      id,
      approvals + "/" + encodeURIComponent(requestId)
    );
    if (approval.approval_id !== requestId) throw unavailable();
    if (approval.execution_status === "uncertain") {
      const operation = (await operations(id)).find(
        op => op.approval_id === requestId && op.session_id === approval.session_id
      );
      if (operation) return { operation };
    }
    return { approval };
  }
  return {
    async list(id) {
      // Older computers have neither resource. Their session requests still work.
      const legacy = (err: unknown) => {
        if ([403, 404, 405].includes(toComputerApiError(err).status)) return [];
        throw err;
      };
      const [pending, uncertain] = await Promise.all([
        calls
          .read<Schema["ToolApprovalListResponse"]>(id, approvals)
          .then(data => data.approvals ?? [])
          .catch(legacy),
        operations(id).catch(legacy),
      ]);
      return [
        ...pending.filter(a => a.approval_status === "pending").map(approval => ({ approval })),
        ...uncertain.filter(op => op.state === "uncertain").map(operation => ({ operation })),
      ];
    },
    async read(target) {
      if (target.requestId.startsWith("op_")) {
        const operation = (await operations(target.computerId)).find(
          op => op.id === target.requestId && op.session_id === target.sessionId
        );
        if (!operation) throw new ComputerApiError({ status: 404, code: "operation_not_found" });
        return { operation };
      }
      const action = await current(target.computerId, target.requestId);
      if ((action.approval ?? action.operation).session_id !== target.sessionId)
        throw unavailable();
      return action;
    },
    async resolve(target, action, decision) {
      const { computerId: id, requestId } = target;
      if (action.operation && "sent" in decision) {
        const op = action.operation;
        if (op.session_id !== target.sessionId || op.id !== requestId) throw unavailable();
        const path =
          instances +
          "/" +
          encodeURIComponent(op.instance_id) +
          "/operations/" +
          encodeURIComponent(op.id) +
          "/resolve";
        return { operation: await calls.read<Operation>(id, path, jsonPost(decision)) };
      }
      if (
        !action.approval ||
        !("decision" in decision) ||
        action.approval.session_id !== target.sessionId ||
        action.approval.approval_id !== requestId
      )
        throw unavailable();
      const approval = await calls.read<Approval>(
        id,
        approvals + "/" + encodeURIComponent(requestId) + "/resolve",
        jsonPost(decision)
      );
      if (approval.execution_status === "uncertain") return current(id, requestId);
      return { approval };
    },
  };
}
