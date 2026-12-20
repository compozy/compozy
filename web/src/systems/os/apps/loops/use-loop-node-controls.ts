import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/shell_apps";
import { useLocale } from "@compozy/i18n/react";
import { useState } from "react";

import { toast } from "@compozy/ui";

import {
  buildRerunSet,
  loopControlAnswer,
  LoopLifecycleConflictError,
  type LoopAmendment,
  type LoopDefinition,
  type LoopGraph,
  LoopInputValidationError,
  type LoopNodeLifecycle,
  type LoopNodeTimetravelCapability,
  type LoopNodeVerb,
  type LoopNodeVerbCommit,
  type LoopNodeVerbRequest,
  loopNodeVerbs,
  loopNodeWaitResumeItemIndex,
  LoopRequestError,
  LoopTimetravelError,
  useAmendLoopNode,
  useCancelLoopNode,
  usePauseLoopNode,
  useRequeueLoopNode,
  useRerunLoopRun,
  useResumeLoopNode,
} from "@/systems/loops";

export interface LoopNodeControlsContext {
  definition?: LoopDefinition;

  graph: LoopGraph | null;
  runStatus?: string;

  isGenerationBusy: boolean;

  amendments?: readonly LoopAmendment[];
}

type LoopNodeTimetravelVerb = "amend" | "rerun";

interface LoopNodeTimetravelRequest {
  verb: LoopNodeTimetravelVerb;
  node: LoopNodeLifecycle;
}

function asRecord(value: unknown): Record<string, unknown> | null {
  return typeof value === "object" && value !== null ? (value as Record<string, unknown>) : null;
}

function nodeOutputSchema(definition: LoopDefinition | undefined, nodeId: string): unknown {
  const node = definition?.graph.nodes.find(entry => entry.id === nodeId);
  if (!node) return undefined;
  return asRecord(node.params)?.output_schema ?? node.output_schema;
}

function amendedOutput(
  amendments: readonly LoopAmendment[] | undefined,
  node: LoopNodeLifecycle
): unknown {
  let newest: LoopAmendment | undefined;
  for (const amendment of amendments ?? []) {
    if (amendment.node_id !== node.nodeId || amendment.generation !== node.generation) continue;
    if (node.itemIndex !== null && amendment.item_index !== node.itemIndex) continue;
    if (!newest || amendment.amendment_seq > newest.amendment_seq) newest = amendment;
  }
  if (!newest) return undefined;
  return newest.amended ?? newest.original;
}

type NodeControlError =
  | { kind: "request"; message?: string }
  | { kind: "invalidPayload"; message?: string }
  | { kind: "closedWait" };

function nodeControlErrorMessage(error: NodeControlError, locale: Locale): string {
  switch (error.kind) {
    case "request":
      return error.message ?? m.shell_apps_the_request_did_not_go_through({}, { locale });
    case "invalidPayload":
      return m.shell_apps_that_payload_isnt_valid_json(
        { value: error.message ?? m.shell_apps_unparseable({}, { locale }) },
        { locale }
      );
    case "closedWait":
      return m.shell_apps_this_wait_is_no_longer_open({}, { locale });
  }
}

type AnswerInput = Parameters<typeof loopControlAnswer>[0];

function timetravelAnswerInput(failure: unknown, subject: string): AnswerInput | null {
  if (!(failure instanceof LoopTimetravelError) && !(failure instanceof LoopRequestError)) {
    return null;
  }
  const details = failure.details;
  return {
    code: failure.code,
    message: failure.message,
    actualState: details.actual_state ?? "",
    allowedTransitions: (details.allowed_transitions ?? "")
      .split(",")
      .map(verb => verb.trim())
      .filter(verb => verb !== ""),
    winnerActorKind: details.winner_actor_kind ?? "",
    winnerActorId: details.winner_actor_id ?? "",
    winnerReason: details.winner_reason ?? "",
    winnerRequestedAt: details.winner_requested_at ?? "",
    subject,
  };
}

export function useLoopNodeControls(
  workspaceId: string,
  runId: string,
  context: LoopNodeControlsContext
) {
  const locale = useLocale();
  const [request, setRequest] = useState<LoopNodeVerbRequest | null>(null);
  const [answer, setAnswer] = useState<AnswerInput | undefined>(undefined);
  const [error, setError] = useState<NodeControlError>();
  const [quarantineNodeId, setQuarantineNodeId] = useState<string | null>(null);
  const [timetravel, setTimetravel] = useState<LoopNodeTimetravelRequest | null>(null);
  const [timetravelRefusal, setTimetravelRefusal] = useState<AnswerInput | null>(null);
  const [amendFieldErrors, setAmendFieldErrors] = useState<Readonly<Record<string, string>>>();

  const pauseNode = usePauseLoopNode();
  const resumeNode = useResumeLoopNode();
  const cancelNode = useCancelLoopNode();
  const requeueNode = useRequeueLoopNode();
  const amendMutation = useAmendLoopNode();
  const rerunMutation = useRerunLoopRun();

  const isPending =
    pauseNode.isPending || resumeNode.isPending || cancelNode.isPending || requeueNode.isPending;

  const isTimetravelPending = amendMutation.isPending || rerunMutation.isPending;

  const closeDialog = () => {
    setRequest(null);
    setAnswer(undefined);
    setError(undefined);
  };

  const closeTimetravel = () => {
    setTimetravel(null);
    setTimetravelRefusal(null);
    setAmendFieldErrors(undefined);
  };

  const timetravelFor = (node: LoopNodeLifecycle): LoopNodeTimetravelCapability => ({
    hasOutputShape: nodeOutputSchema(context.definition, node.nodeId) !== undefined,
    isGenerationBusy: context.isGenerationBusy,
  });

  const nodeVerbs = (node: LoopNodeLifecycle): LoopNodeVerb[] =>
    loopNodeVerbs(node, context.runStatus, timetravelFor(node));

  const handleError = (failure: unknown, node: LoopNodeLifecycle) => {
    if (failure instanceof LoopLifecycleConflictError) {
      const conflict: LoopLifecycleConflictError = failure;
      const input: AnswerInput = {
        code: conflict.code,
        message: conflict.message,
        actualState: conflict.actualState,
        allowedTransitions: conflict.allowedTransitions,
        winnerActorKind: conflict.winnerActorKind,
        winnerActorId: conflict.winnerActorId,
        winnerReason: conflict.winnerReason,
        winnerRequestedAt: conflict.winnerRequestedAt,
        subject: node.nodeId,
      };
      const resolved = loopControlAnswer(input, locale);
      // Information, not an error: the daemon answered, the state simply moved.
      toast.info(resolved.title, { description: resolved.detail });
      setAnswer(input);
      setError(undefined);
      return;
    }
    const issue: NodeControlError = {
      kind: "request",
      ...(failure instanceof Error ? { message: failure.message } : {}),
    };
    toast.error(nodeControlErrorMessage(issue, locale));
    setAnswer(undefined);
    setError(issue);
  };

  const onVerb = (verb: LoopNodeVerb, node: LoopNodeLifecycle) => {
    setAnswer(undefined);
    setError(undefined);
    if (verb === "open-quarantine") {
      setQuarantineNodeId(node.nodeId);
      return;
    }
    if (verb === "amend" || verb === "rerun") {
      if (!nodeVerbs(node).includes(verb)) return;
      closeTimetravel();
      setTimetravel({ verb, node });
      return;
    }
    setRequest({ verb, node });
  };

  const handleTimetravelFailure = (failure: unknown, node: LoopNodeLifecycle) => {
    const input = timetravelAnswerInput(failure, node.nodeId);
    if (input) {
      const resolved = loopControlAnswer(input, locale);
      toast.info(resolved.title, { description: resolved.detail });
      setTimetravelRefusal(input);
      return;
    }
    const message =
      failure instanceof Error
        ? failure.message
        : m.shell_apps_the_request_did_not_go_through({}, { locale });
    toast.error(message);
    setTimetravelRefusal(null);
  };

  const commitAmend = async ({
    payload,
    reason,
  }: {
    payload: Record<string, unknown>;
    reason: string;
  }) => {
    const node = timetravel?.node;
    if (!node) return;
    const trimmedReason = reason.trim();
    setTimetravelRefusal(null);
    setAmendFieldErrors(undefined);
    try {
      await amendMutation.mutateAsync({
        workspaceId,
        runId,
        nodeId: node.nodeId,
        data: {
          generation: node.generation,
          item_index: node.itemIndex ?? undefined,
          payload,
          reason: trimmedReason === "" ? undefined : trimmedReason,
        },
      });
      toast.success(m.shell_apps_output_amended({ nodeId: node.nodeId }, { locale }));
      closeTimetravel();
    } catch (failure) {
      if (failure instanceof LoopInputValidationError) {
        setAmendFieldErrors(failure.fieldErrors);
        setTimetravelRefusal(null);
        return;
      }
      if (failure instanceof LoopRequestError && Object.keys(failure.fieldErrors).length > 0) {
        setAmendFieldErrors(failure.fieldErrors);
        setTimetravelRefusal(null);
        return;
      }
      handleTimetravelFailure(failure, node);
    }
  };

  const commitRerun = async ({ reason }: { reason: string }) => {
    const node = timetravel?.node;
    if (!node) return;
    const trimmedReason = reason.trim();
    setTimetravelRefusal(null);
    try {
      const result = await rerunMutation.mutateAsync({
        workspaceId,
        runId,
        data: {
          from_node: node.nodeId,
          reason: trimmedReason === "" ? undefined : trimmedReason,
        },
      });
      toast.success(
        m.shell_apps_generation_opened_from(
          { generation: result.generation, nodeId: node.nodeId },
          { locale }
        )
      );
      closeTimetravel();
    } catch (failure) {
      handleTimetravelFailure(failure, node);
    }
  };

  const commit = ({ verb, node, mode, payload, reason }: LoopNodeVerbCommit) => {
    const target = { workspaceId, runId, nodeId: node.nodeId };
    const trimmedReason = reason?.trim() ?? "";
    const reasonBody = trimmedReason === "" ? {} : { reason: trimmedReason };
    const onSuccess = (message: string) => () => {
      toast.success(message);
      closeDialog();
    };
    const onError = (failure: unknown) => handleError(failure, node);
    switch (verb) {
      case "pause":
        pauseNode.mutate(
          { ...target, data: { mode: mode ?? "drain", ...reasonBody } },
          {
            onSuccess: onSuccess(m.shell_apps_paused_2({ nodeId: node.nodeId }, { locale })),
            onError,
          }
        );
        return;
      case "resume":
      case "resume-reset-attempts":
      case "resume-immediate":
        resumeNode.mutate(
          { ...target, data: { mode: mode ?? "plain" } },
          {
            onSuccess: onSuccess(m.shell_apps_resumed({ nodeId: node.nodeId }, { locale })),
            onError,
          }
        );
        return;
      case "resume-wait": {
        // A by-hand wait resume stands in for the event, so the payload must be
        // real JSON; the daemon validates it against the wait's expectation.
        let parsed: unknown;
        try {
          parsed = payload && payload.trim() !== "" ? JSON.parse(payload) : {};
        } catch (parseError) {
          setAnswer(undefined);
          setError({
            kind: "invalidPayload",
            ...(parseError instanceof Error ? { message: parseError.message } : {}),
          });
          return;
        }
        const itemIndex = loopNodeWaitResumeItemIndex(node);
        if (itemIndex === undefined) {
          setAnswer(undefined);
          setError({ kind: "closedWait" });
          return;
        }
        resumeNode.mutate(
          {
            ...target,
            data: { mode: "plain", item_index: itemIndex, payload: parsed },
          },
          {
            onSuccess: onSuccess(m.shell_apps_resumed({ nodeId: node.nodeId }, { locale })),
            onError,
          }
        );
        return;
      }
      case "cancel":
        cancelNode.mutate(
          { ...target, data: reasonBody },
          {
            onSuccess: onSuccess(m.shell_apps_canceled({ nodeId: node.nodeId }, { locale })),
            onError,
          }
        );
        return;
      case "requeue":
        requeueNode.mutate(
          { ...target, data: reasonBody },
          {
            onSuccess: () => {
              toast.success(m.shell_apps_requeued({ nodeId: node.nodeId }, { locale }));
              closeDialog();
              setQuarantineNodeId(null);
            },
            onError,
          }
        );
        return;
      default:
        return;
    }
  };

  const amendNode = timetravel?.verb === "amend" ? timetravel.node : null;
  const rerunNode = timetravel?.verb === "rerun" ? timetravel.node : null;
  return {
    request,
    answer: answer && loopControlAnswer(answer, locale),
    error: error && nodeControlErrorMessage(error, locale),
    isPending,

    isBusy: isPending || isTimetravelPending,
    quarantineNodeId,
    onVerb,
    commit,
    closeDialog,
    openQuarantine: (nodeId: string) => setQuarantineNodeId(nodeId),
    closeQuarantine: () => setQuarantineNodeId(null),

    timetravelFor,
    amendNode,
    amendOriginalOutput: amendNode ? amendedOutput(context.amendments, amendNode) : undefined,
    amendOutputSchema: amendNode
      ? nodeOutputSchema(context.definition, amendNode.nodeId)
      : undefined,
    amendFieldErrors,
    rerunNode,
    rerunSet: buildRerunSet(context.graph, rerunNode?.nodeId ?? ""),
    timetravelAnswer: timetravelRefusal && loopControlAnswer(timetravelRefusal, locale),
    isTimetravelPending,
    commitAmend,
    commitRerun,
    closeTimetravel,
  };
}
