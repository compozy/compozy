import * as m from "@compozy/i18n/messages/approvals";
import { useLocale } from "@compozy/i18n/react";
import { Plus } from "@compozy/ui/icons";

import {
  Button,
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  Field,
  FieldError,
  FieldLabel,
  FieldTitle,
  Input,
  RadioCardGroup,
  Spinner,
} from "@compozy/ui";

import type { ToolApprovalGrantSetDraft } from "../hooks/use-tool-approval-grants-panel";

export interface ToolApprovalGrantSetDialogProps {
  draft: ToolApprovalGrantSetDraft;
  open: boolean;
  isPending: boolean;
  canSubmit: boolean;
  error: string | null;
  onChange: (draft: ToolApprovalGrantSetDraft) => void;
  onOpenChange: (open: boolean) => void;
  onSubmit: () => void;
}

/** Explicit wider-decision editor. Exact input grants remain prompt-origin only. */
export function ToolApprovalGrantSetDialog({
  draft,
  open,
  isPending,
  canSubmit,
  error,
  onChange,
  onOpenChange,
  onSubmit,
}: ToolApprovalGrantSetDialogProps) {
  const locale = useLocale();
  const scopeOptions = [
    {
      value: "agent",
      title: m.approvals_one_agent({}, { locale }),
      description: m.approvals_this_tool_for_one_agent_on_every_request({}, { locale }),
      "data-testid": "tool-approval-grant-scope-agent",
    },
    {
      value: "tool",
      title: m.approvals_every_agent({}, { locale }),
      description: m.approvals_this_tool_for_every_agent_in_the_project({}, { locale }),
      "data-testid": "tool-approval-grant-scope-tool",
    },
  ] as const;

  const decisionOptions = [
    {
      value: "allow",
      title: m.approvals_allow({}, { locale }),
      description: m.approvals_allow_description({}, { locale }),
      "data-testid": "tool-approval-grant-decision-allow",
    },
    {
      value: "reject",
      title: m.approvals_block({}, { locale }),
      description: m.approvals_block_description({}, { locale }),
      "data-testid": "tool-approval-grant-decision-reject",
    },
  ] as const;

  return (
    <Dialog onOpenChange={onOpenChange} open={open}>
      <DialogContent
        className="grid-rows-[auto_minmax(0,1fr)_auto_auto] max-h-[min(var(--height-modal-tall),calc(100vh-2rem))] gap-0 overflow-hidden p-0 sm:max-w-xl"
        data-testid="tool-approval-grant-set-dialog"
        showCloseButton={false}
      >
        <form
          className="contents"
          onSubmit={event => {
            event.preventDefault();
            onSubmit();
          }}
        >
          <DialogHeader variant="ruled">
            <DialogTitle>{m.approvals_add_dialog_title({}, { locale })}</DialogTitle>
            <DialogDescription>
              {m.approvals_add_dialog_description({}, { locale })}
            </DialogDescription>
          </DialogHeader>

          <div className="@container/rule min-h-0 overflow-y-auto px-5 py-4">
            <div className="flex flex-col gap-4">
              <Field>
                <FieldTitle>{m.approvals_applies_to({}, { locale })}</FieldTitle>
                <RadioCardGroup
                  aria-label={m.approvals_remembered_decision_scope({}, { locale })}
                  aria-required="true"
                  className="grid-cols-1 @md/rule:grid-cols-2"
                  disabled={isPending}
                  options={scopeOptions}
                  value={draft.scope || null}
                  onValueChange={scope => onChange({ ...draft, scope })}
                />
              </Field>

              <div
                className={
                  draft.scope === "agent" ? "grid gap-4 @md/rule:grid-cols-[3fr_2fr]" : undefined
                }
              >
                <Field>
                  <FieldLabel htmlFor="tool-approval-grant-tool-id">
                    {m.approvals_tool({}, { locale })}
                  </FieldLabel>
                  <Input
                    autoComplete="off"
                    disabled={isPending}
                    className="font-mono"
                    data-testid="tool-approval-grant-tool-id"
                    id="tool-approval-grant-tool-id"
                    onChange={event => onChange({ ...draft, toolId: event.target.value })}
                    placeholder="compozy__workspace_list"
                    required
                    value={draft.toolId}
                  />
                </Field>

                {draft.scope === "agent" ? (
                  <Field>
                    <FieldLabel htmlFor="tool-approval-grant-agent-name">
                      {m.approvals_agent({}, { locale })}
                    </FieldLabel>
                    <Input
                      autoComplete="off"
                      disabled={isPending}
                      className="font-mono"
                      data-testid="tool-approval-grant-agent-name"
                      id="tool-approval-grant-agent-name"
                      onChange={event => onChange({ ...draft, agentName: event.target.value })}
                      placeholder="claude-code"
                      required
                      value={draft.agentName}
                    />
                  </Field>
                ) : null}
              </div>

              <Field>
                <FieldTitle>{m.approvals_decision({}, { locale })}</FieldTitle>
                <RadioCardGroup
                  aria-label={m.approvals_remembered_decision({}, { locale })}
                  aria-required="true"
                  className="grid-cols-1 @md/rule:grid-cols-2"
                  disabled={isPending}
                  options={decisionOptions}
                  value={draft.decision || null}
                  onValueChange={decision => onChange({ ...draft, decision })}
                />
              </Field>
            </div>
          </div>

          {error ? (
            <FieldError
              className="max-h-24 overflow-y-auto border-t border-line px-5 py-3"
              data-testid="tool-approval-grant-set-error"
            >
              {error}
            </FieldError>
          ) : null}

          <DialogFooter
            className="mx-0 mb-0 rounded-b-xl border-t border-line bg-transparent px-5 py-3"
            variant="ruled"
          >
            <Button
              disabled={isPending}
              onClick={() => onOpenChange(false)}
              type="button"
              variant="ghost"
            >
              {m.approvals_cancel({}, { locale })}
            </Button>
            <Button
              data-testid="tool-approval-grant-set-confirm"
              aria-busy={isPending}
              disabled={!canSubmit || isPending}
              type="submit"
            >
              {isPending ? <Spinner aria-hidden="true" /> : <Plus aria-hidden="true" />}
              {m.approvals_add_rule({}, { locale })}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
