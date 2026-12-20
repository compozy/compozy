import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/marketplace";
import { useLocale } from "@compozy/i18n/react";
import {
  Alert,
  AlertActions,
  AlertDescription,
  AlertTitle,
  Button,
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  Pill,
  Spinner,
} from "@compozy/ui";

import type { ExtensionEntry, ExtensionInputStatus } from "@/systems/extensions";

import { ExtensionInputFields, type ExtensionInputAnnotation } from "./extension-input-fields";
import { ExtensionSetupSignInHint } from "./extension-setup-sign-in";
import { pendingField, useExtensionSetupDialog } from "./use-extension-setup-dialog";

// Only the extension process misses a daemon_env value; an MCP server reads the daemon environment.
function daemonEnvNote(input: ExtensionInputStatus, locale = getLocale()): string {
  return input.targets.includes("subprocess")
    ? m.marketplace_uses_the_daemon_environment_the_extension_process_does({}, { locale })
    : m.marketplace_uses_the_daemon_environment_a_value_saved_here({}, { locale });
}

interface ExtensionSetupDialogProps {
  extension: ExtensionEntry;
  onClose: () => void;
}

/**
 * Setup for one installed instance. Every label keys off the daemon's `state`, never the `set`
 * boolean, so a `daemon_env` input is never shown as Set. Fields start empty: an empty field keeps
 * the current value, so Save sends only what the operator typed. Mount it only while open.
 */
export function ExtensionSetupDialog({ extension, onClose }: ExtensionSetupDialogProps) {
  const locale = useLocale();

  const {
    firstPending,
    fieldErrors,
    form,
    formRef,
    inputs,
    remaining,
    save,
    saveError,
    state,
    submit,
  } = useExtensionSetupDialog(extension, onClose);

  return (
    <Dialog onOpenChange={open => (open ? undefined : onClose())} open>
      <DialogContent
        className="flex max-h-[min(var(--height-modal-md),80vh)] flex-col sm:max-w-(--width-modal-sm)"
        data-testid="extension-setup-dialog"
        initialFocus={() => pendingField(formRef.current, firstPending) ?? true}
        unframed
      >
        <form
          className="flex min-h-0 flex-1 flex-col"
          onSubmit={event => {
            event.preventDefault();
            if (!save.isPending && state.data && form.valid) void submit();
          }}
          ref={formRef}
        >
          <DialogHeader variant="ruled">
            <DialogTitle>
              {m.marketplace_set_up({}, { locale })} {extension.name}
            </DialogTitle>
            <DialogDescription>
              {m.marketplace_leave_a_field_empty_to_keep_its_current({}, { locale })}
            </DialogDescription>
          </DialogHeader>
          <div className="flex min-h-0 flex-1 flex-col gap-4 overflow-y-auto px-5 py-4">
            {state.isLoading ? (
              <Spinner
                aria-label={m.marketplace_loading_setup({}, { locale })}
                data-testid="extension-setup-loading"
              />
            ) : state.error ? (
              <Alert data-testid="extension-setup-load-error" variant="destructive">
                <AlertTitle>{m.marketplace_setup_could_not_be_loaded({}, { locale })}</AlertTitle>
                <AlertDescription>{state.error.message}</AlertDescription>
                <AlertActions>
                  <Button onClick={() => void state.refetch()} size="sm" type="button">
                    {m.marketplace_retry({}, { locale })}
                  </Button>
                </AlertActions>
              </Alert>
            ) : (
              <>
                {remaining.length > 0 ? (
                  <Alert data-testid="extension-setup-remaining" role="status" variant="warning">
                    <AlertTitle>{m.marketplace_still_needs_setup({}, { locale })}</AlertTitle>
                    <AlertDescription>{remaining.join(", ")}</AlertDescription>
                  </Alert>
                ) : null}
                {saveError ? (
                  <Alert data-testid="extension-setup-save-error" variant="destructive">
                    <AlertTitle>{m.marketplace_setup_was_not_saved({}, { locale })}</AlertTitle>
                    <AlertDescription>{saveError.message}</AlertDescription>
                  </Alert>
                ) : null}
                <ExtensionInputFields
                  annotate={definition => annotateInput(inputs, definition.id, locale)}
                  disabled={save.isPending}
                  fieldErrors={fieldErrors}
                  form={form}
                />
                <ExtensionSetupSignInHint
                  serverNames={state.data?.mcp_auth_servers ?? []}
                  servers={extension.mcp_servers}
                />
              </>
            )}
          </div>
          <DialogFooter variant="ruled">
            <Button disabled={save.isPending} onClick={onClose} type="button" variant="ghost">
              {m.marketplace_cancel({}, { locale })}
            </Button>
            <Button
              data-testid="extension-setup-save"
              disabled={save.isPending || !state.data || !form.valid}
              type="submit"
            >
              {save.isPending ? <Spinner aria-hidden="true" className="size-3.5" /> : null}
              {save.isPending
                ? m.marketplace_saving({}, { locale })
                : m.marketplace_save({}, { locale })}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}

/**
 * Form definitions for setup: nothing is required and nothing is prefilled, so an empty field
 * keeps the stored value and only typed fields reach the request. State drives the markers.
 */

function annotateInput(
  inputs: readonly ExtensionInputStatus[],
  id: string,
  locale = getLocale()
): ExtensionInputAnnotation | undefined {
  const input = inputs.find(item => item.id === id);
  if (!input) return undefined;
  switch (input.state) {
    case "set":
      return {
        marker: (
          <span className="text-form-hint whitespace-nowrap text-muted-foreground">
            {m.marketplace_set({}, { locale })}
          </span>
        ),
      };
    case "invalid":
      return {
        marker: (
          <SetupStateMarker tone="destructive">
            {m.marketplace_invalid({}, { locale })}
          </SetupStateMarker>
        ),
        description: m.marketplace_the_stored_value_is_no_longer_valid_enter({}, { locale }),
      };
    case "daemon_env":
      return {
        marker: (
          <SetupStateMarker tone="warning">
            {m.marketplace_missing({}, { locale })}
          </SetupStateMarker>
        ),
        description: daemonEnvNote(input, locale),
      };
    default:
      return input.required
        ? {
            marker: (
              <SetupStateMarker tone="warning">
                {m.marketplace_missing({}, { locale })}
              </SetupStateMarker>
            ),
          }
        : undefined;
  }
}

function SetupStateMarker({
  children,
  tone,
}: {
  children: string;
  tone: "warning" | "destructive";
}) {
  return (
    <Pill form="plain" tone={tone}>
      <Pill.Dot />
      {children}
    </Pill>
  );
}
