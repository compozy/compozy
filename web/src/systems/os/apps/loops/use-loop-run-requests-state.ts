import * as m from "@compozy/i18n/messages/shell_apps";
import { useLocale } from "@compozy/i18n/react";
import { useState } from "react";

import { toast } from "@compozy/ui";

import {
  LoopInputValidationError,
  type LoopRequestAnswerInput,
  LoopRequestError,
  useLoopRequestDetail,
  useRespondLoopRequest,
} from "@/systems/loops";

export interface LoopRequestTarget {
  generation: number;
  nodeId: string;
  itemIndex: number;
}

export function loopRequestTargetKey(target: LoopRequestTarget): string {
  return `${target.generation}:${target.nodeId}:${target.itemIndex}`;
}

function sameTarget(left: LoopRequestTarget | null, right: LoopRequestTarget): boolean {
  return (
    left !== null &&
    left.generation === right.generation &&
    left.nodeId === right.nodeId &&
    left.itemIndex === right.itemIndex
  );
}

export function useLoopRunRequestsState(workspaceId: string, runId: string) {
  const locale = useLocale();
  const [engaged, setEngaged] = useState<LoopRequestTarget | null>(null);
  const [fieldErrors, setFieldErrors] = useState<Readonly<Record<string, string>> | undefined>(
    undefined
  );
  const [refusal, setRefusal] = useState<string | undefined>(undefined);
  const [wantsFullContext, setWantsFullContext] = useState(false);
  const respondMutation = useRespondLoopRequest();

  const contextEnabled = wantsFullContext && engaged !== null;
  const contextQuery = useLoopRequestDetail(
    workspaceId,
    runId,
    engaged?.generation ?? 0,
    contextEnabled ? engaged.nodeId : "",
    engaged?.itemIndex,
    contextEnabled
  );

  const clearFeedback = () => {
    setFieldErrors(undefined);
    setRefusal(undefined);
  };

  const engage = (target: LoopRequestTarget) => {
    if (sameTarget(engaged, target)) return;
    setEngaged(target);
    setWantsFullContext(false);
    clearFeedback();
  };

  const handleRequestFullContext = (generation: number, nodeId: string, itemIndex: number) => {
    engage({ generation, nodeId, itemIndex });
    setWantsFullContext(true);
  };

  const handleAnswerRequest = async (input: LoopRequestAnswerInput) => {
    engage({ generation: input.generation, nodeId: input.nodeId, itemIndex: input.itemIndex });
    clearFeedback();
    try {
      await respondMutation.mutateAsync({
        workspaceId,
        runId,
        nodeId: input.nodeId,
        data: {
          generation: input.generation,
          decision: input.decision,
          item_index: input.itemIndex,
          note: input.note,
          payload: input.payload,
        },
      });
      toast.success(m.shell_apps_answer_recorded({}, { locale }));
      setEngaged(null);
      setWantsFullContext(false);
      clearFeedback();
    } catch (failure) {
      if (failure instanceof LoopInputValidationError) {
        setFieldErrors(failure.fieldErrors);
        setRefusal(undefined);
        return;
      }
      if (failure instanceof LoopRequestError) {
        const daemonFields = failure.fieldErrors;

        if (failure.isAnswerable && Object.keys(daemonFields).length > 0) {
          setFieldErrors(daemonFields);
          setRefusal(undefined);
          return;
        }
        setFieldErrors(undefined);
        setRefusal(failure.message);
        toast.info(failure.message);
        return;
      }
      clearFeedback();
      toast.error(
        failure instanceof Error
          ? failure.message
          : m.shell_apps_the_answer_did_not_go_through({}, { locale })
      );
    }
  };

  return {
    engagedKey: engaged === null ? undefined : loopRequestTargetKey(engaged),

    isAnswerPending: respondMutation.isPending,
    fieldErrors,
    refusal,
    fullContext: contextEnabled ? contextQuery.data?.context : undefined,
    fullContextError: contextEnabled && contextQuery.error ? contextQuery.error.message : undefined,
    isLoadingFullContext: contextEnabled && contextQuery.isPending,
    onRequestFullContext: handleRequestFullContext,
    onAnswer: handleAnswerRequest,
  };
}
