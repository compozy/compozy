import * as m from "@compozy/i18n/messages/agent";
import { useLocale } from "@compozy/i18n/react";
import { useState, type ReactNode } from "react";
import { useNavigate } from "@tanstack/react-router";

import { ConfirmDialog, toast } from "@compozy/ui";

import { useProfileReadScope } from "@/systems/profiles";

import { useDeleteAgent } from "./use-agents";
import type { AgentPayload, DeleteAgentResponse } from "../types";

export interface UseAgentDeleteFlowOptions {
  agent: AgentPayload | undefined;
  workspaceId: string | null;
}

export interface UseAgentDeleteFlowResult {
  open: boolean;
  openDialog: () => void;
  closeDialog: () => void;
  confirmDialog: ReactNode;
  isDeleting: boolean;
}

export function useAgentDeleteFlow({
  agent,
  workspaceId,
}: UseAgentDeleteFlowOptions): UseAgentDeleteFlowResult {
  const locale = useLocale();

  const navigate = useNavigate();
  const { destination } = useProfileReadScope();
  const deleteAgent = useDeleteAgent();
  const [open, setOpen] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const openDialog = () => {
    setError(null);
    setOpen(true);
  };

  const closeDialog = () => {
    if (deleteAgent.isPending) return;
    setOpen(false);
    setError(null);
  };

  const onConfirm = () => {
    if (!agent) return;
    setError(null);
    deleteAgent.mutate(
      { name: agent.name, workspace: workspaceId, profile: destination },
      {
        onSuccess: (result: DeleteAgentResponse) => {
          setOpen(false);
          const unshadowed = result.unshadowed_origin;
          if (unshadowed) {
            toast.success(m.agent_agent_deleted({}, { locale }), {
              description: m.agent_the_unshadowed_definition_is_now_active(
                { unshadowed },
                { locale }
              ),
            });
          } else {
            toast.success(m.agent_agent_deleted({}, { locale }));
          }
          void navigate({ to: "/agents" });
        },
        onError: err => {
          setError(
            err instanceof Error ? err.message : m.agent_couldnt_delete_agent({}, { locale })
          );
        },
      }
    );
  };

  const baseDescription = agent ? (
    <>
      {m.agent_this_removes_the_agent_definition_for({}, { locale })}
      <code className="font-mono text-fg">{agent.name}</code>
      {m.agent_sessions_remain({}, { locale })}
      {agent.kind === "always_on"
        ? m.agent_its_memory_is_put_away_not_erased({}, { locale })
        : null}
    </>
  ) : null;
  const description = agent ? (
    agent.origin === "workspace" ? (
      <>
        {baseDescription}
        {m.agent_if_a_global_definition_with_this_name_exists({}, { locale })}
      </>
    ) : (
      baseDescription
    )
  ) : null;

  const confirmDialog = (
    <ConfirmDialog
      open={open && Boolean(agent)}
      tone="destructive"
      title={m.agent_delete_agent({}, { locale })}
      description={description}
      error={error}
      isPending={deleteAgent.isPending}
      confirmLabel={
        deleteAgent.isPending
          ? m.agent_deleting({}, { locale })
          : m.agent_delete_agent({}, { locale })
      }
      cancelLabel={m.agent_cancel({}, { locale })}
      confirmTyping={agent?.name}
      contentProps={{ "data-testid": "agent-delete-dialog" }}
      descriptionProps={{ "data-testid": "agent-delete-description" }}
      errorProps={{ "data-testid": "agent-delete-error" }}
      confirmButtonProps={{ "data-testid": "agent-delete-confirm" }}
      cancelButtonProps={{ "data-testid": "agent-delete-cancel" }}
      confirmInputProps={{ "data-testid": "agent-delete-confirm-typing" }}
      onConfirm={onConfirm}
      onOpenChange={next => {
        if (!next) closeDialog();
      }}
    />
  );

  return {
    open,
    openDialog,
    closeDialog,
    confirmDialog,
    isDeleting: deleteAgent.isPending,
  };
}
