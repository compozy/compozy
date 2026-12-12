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

const SCOPE_OPTIONS = [
  {
    value: "agent",
    title: "One agent",
    description: "This tool, for one agent, on every request",
    "data-testid": "tool-approval-grant-scope-agent",
  },
  {
    value: "tool",
    title: "Every agent",
    description: "This tool, for every agent in the project",
    "data-testid": "tool-approval-grant-scope-tool",
  },
] as const;

const DECISION_OPTIONS = [
  {
    value: "allow",
    title: "Allow",
    description: "Don't ask again when your project's settings permit it",
    "data-testid": "tool-approval-grant-decision-allow",
  },
  {
    value: "reject",
    title: "Block",
    description: "Block matching requests without asking",
    "data-testid": "tool-approval-grant-decision-reject",
  },
] as const;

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
            <DialogTitle>Add a rule</DialogTitle>
            <DialogDescription>
              Remember a decision for a tool beyond one exact request. Your project&apos;s tool
              settings still decide what is allowed.
            </DialogDescription>
          </DialogHeader>

          <div className="@container/rule min-h-0 overflow-y-auto px-5 py-4">
            <div className="flex flex-col gap-4">
              <Field>
                <FieldTitle>Applies to</FieldTitle>
                <RadioCardGroup
                  aria-label="Remembered decision scope"
                  aria-required="true"
                  className="grid-cols-1 @md/rule:grid-cols-2"
                  disabled={isPending}
                  options={SCOPE_OPTIONS}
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
                  <FieldLabel htmlFor="tool-approval-grant-tool-id">Tool</FieldLabel>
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
                    <FieldLabel htmlFor="tool-approval-grant-agent-name">Agent</FieldLabel>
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
                <FieldTitle>Decision</FieldTitle>
                <RadioCardGroup
                  aria-label="Remembered decision"
                  aria-required="true"
                  className="grid-cols-1 @md/rule:grid-cols-2"
                  disabled={isPending}
                  options={DECISION_OPTIONS}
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
              Cancel
            </Button>
            <Button
              data-testid="tool-approval-grant-set-confirm"
              aria-busy={isPending}
              disabled={!canSubmit || isPending}
              type="submit"
            >
              {isPending ? <Spinner aria-hidden="true" /> : <Plus aria-hidden="true" />}
              Add rule
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
