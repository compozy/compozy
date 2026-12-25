import * as m from "@compozy/i18n/messages/workspace";
import { useLocale } from "@compozy/i18n/react";
import { GitBranchIcon, GitPullRequestIcon } from "@compozy/ui/icons";
import { useId, useState } from "react";

import {
  Alert,
  AlertDescription,
  Button,
  Dialog,
  DialogContent,
  DialogFooter,
  dialogShellClass,
  Empty,
  EntityDialogBody,
  EntityDialogHeader,
  Field,
  FieldGroup,
  FieldLabel,
  Input,
  MonoId,
  Pill,
  Textarea,
} from "@compozy/ui";

import { forgeActionLabel, type WorktreeExitLadder } from "../lib/worktree-exit-ladder";
import type { WorktreeExitPlanPayload } from "../types";
import { toWorktreePrDialogModel } from "../lib/worktree-pr-rows";
import {
  WorktreePrActionRows,
  type WorktreePrActionKey,
  type WorktreePrActionRow,
} from "./worktree-pr-action-rows";

interface WorktreePrDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  worktreeName: string;
  branch?: string;
  ladder: WorktreeExitLadder;
  /**
   * Daemon-supplied starting text. The web never composes it and never reads
   * the repository — template resolution happens server-side at action time.
   */
  prefill?: NonNullable<WorktreeExitPlanPayload["pr_prefill"]>;
  submittingKey?: WorktreePrActionKey;
  /** Why the daemon refused to start the action. The typed text stays for a new try. */
  error?: string;
  onSubmit: (row: WorktreePrActionRow, fields: { title: string; body: string }) => void;
}

/**
 * The pull-request step.
 *
 * Title and description start from whatever the daemon supplied and are
 * otherwise empty — template resolution happens server-side at action time, so
 * there is nothing honest for the browser to prefill on its own. With no forge
 * serving the remote, the create path is absent entirely and the compare link
 * is the whole step.
 */
export function WorktreePrDialog({
  open,
  onOpenChange,
  worktreeName,
  branch,
  ladder,
  prefill,
  submittingKey,
  error,
  onSubmit,
}: WorktreePrDialogProps) {
  const locale = useLocale();

  const fieldId = useId();
  const model = toWorktreePrDialogModel(ladder, locale);
  const [title, setTitle] = useState(prefill?.title ?? "");
  const [body, setBody] = useState(prefill?.body ?? "");

  if (model.rows.length === 0) return null;

  const prNumber = ladder.forgeStatus?.pr_number;
  const requestNoun = ladder.forge?.request_noun ?? "pull request";
  const showBody = model.mode === "create" || Boolean(model.blockedReason);
  const headerTitle =
    model.mode === "existing" && prNumber != null
      ? m.workspace_request_noun_pr_number_is_already_open(
          { request_noun: requestNoun, pr_number: prNumber },
          { locale }
        )
      : ladder.forge
        ? forgeActionLabel(ladder.forge.provider, "open_pr", ladder.forge.open_action_label, locale)
        : m.workspace_open_in_browser({}, { locale });

  return (
    <Dialog disablePointerDismissal onOpenChange={onOpenChange} open={open}>
      <DialogContent
        className={`${showBody ? "grid-rows-[auto_minmax(6rem,1fr)_auto]" : "grid-rows-[auto_auto]"} ${dialogShellClass("sm")} overflow-y-auto overscroll-contain`}
        data-blocked={model.blockedReason ? "" : undefined}
        data-mode={model.mode}
        data-slot="worktree-pr-dialog"
        data-submitting={submittingKey ? "" : undefined}
        showCloseButton={false}
        unframed
      >
        <EntityDialogHeader
          eyebrow={worktreeName}
          icon={GitPullRequestIcon}
          onClose={() => onOpenChange(false)}
          title={headerTitle}
        />
        {showBody ? (
          <EntityDialogBody className="flex flex-col gap-4">
            {model.mode === "create" ? (
              <FieldGroup>
                <Field>
                  <FieldLabel htmlFor={`${fieldId}-title`}>
                    {m.workspace_pr_title({}, { locale })}
                  </FieldLabel>
                  <Input
                    dir="auto"
                    disabled={Boolean(submittingKey)}
                    id={`${fieldId}-title`}
                    maxLength={300}
                    onChange={event => setTitle(event.target.value)}
                    placeholder={m.workspace_pr_title({}, { locale })}
                    value={title}
                  />
                </Field>
                <Field>
                  <FieldLabel htmlFor={`${fieldId}-body`}>
                    {m.workspace_pr_description({}, { locale })}
                  </FieldLabel>
                  <Textarea
                    dir="auto"
                    disabled={Boolean(submittingKey)}
                    id={`${fieldId}-body`}
                    onChange={event => setBody(event.target.value)}
                    placeholder={m.workspace_pr_description({}, { locale })}
                    rows={5}
                    value={body}
                  />
                </Field>
              </FieldGroup>
            ) : null}
            {model.blockedReason ? (
              <Empty
                data-slot="worktree-pr-blocked"
                framed
                role="status"
                title={model.blockedReason}
              />
            ) : null}
            {error ? (
              <Alert variant="destructive">
                <AlertDescription className="wrap-anywhere">{error}</AlertDescription>
              </Alert>
            ) : null}
          </EntityDialogBody>
        ) : null}
        <DialogFooter
          className="min-h-editor-footer flex-row flex-wrap items-center justify-end gap-x-3 gap-y-2"
          variant="ruled"
        >
          <span
            className="me-auto flex min-w-0 max-w-full items-start gap-1.5"
            data-slot="worktree-pr-base"
          >
            <GitBranchIcon aria-hidden="true" className="mt-0.5 size-3 shrink-0 text-subtle" />
            <span
              dir="ltr"
              className="min-w-0 text-badge wrap-anywhere [&_[data-slot=mono-id]]:inline [&_[data-slot=mono-id]]:text-muted-foreground [&_[data-slot=mono-id-value]]:whitespace-normal"
            >
              {branch ? (
                <MonoId
                  copy={false}
                  preserveCase
                  size="sm"
                  value={ladder.forge?.head_owner ? `${ladder.forge.head_owner}:${branch}` : branch}
                />
              ) : null}
              {ladder.base ? (
                <span data-slot="worktree-pr-base-target">
                  <span aria-hidden="true" className="text-subtle">
                    {" →\u00a0"}
                  </span>
                  <MonoId
                    copy={false}
                    preserveCase
                    size="sm"
                    value={
                      ladder.forge?.base_repository
                        ? `${ladder.forge.base_repository}:${ladder.base}`
                        : ladder.base
                    }
                  />
                </span>
              ) : null}
              {prNumber != null ? (
                <Pill className="ms-1.5" mono size="xs" tone="info">
                  {`${requestNoun} #${prNumber}`}
                </Pill>
              ) : null}
            </span>
          </span>
          <div className="ms-auto flex min-w-0 max-w-full flex-wrap items-center justify-end gap-2 max-[760px]:[&_button]:min-h-button-cta-lg max-[760px]:[&_[data-slot=split-button-trigger]]:min-w-(--height-button-cta-lg)">
            <Button
              disabled={Boolean(submittingKey)}
              onClick={() => onOpenChange(false)}
              type="button"
              variant="ghost"
            >
              {m.workspace_cancel({}, { locale })}
            </Button>
            <WorktreePrActionRows
              onSelect={row => onSubmit(row, { title, body })}
              rows={model.rows}
              submittingKey={submittingKey}
            />
          </div>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
