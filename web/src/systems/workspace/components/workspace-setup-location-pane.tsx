import * as m from "@compozy/i18n/messages/workspace";
import { useLocale } from "@compozy/i18n/react";
import {
  DirectoryPickerInput,
  Field,
  FieldDescription,
  FieldError,
  FieldHeader,
  FieldLabel,
  FormSection,
  HelpTip,
  Input,
  RequiredMark,
} from "@compozy/ui";

import type { WorkspaceSetupContent } from "../hooks/use-workspace-setup-content";

interface WorkspaceSetupLocationPaneProps {
  setup: WorkspaceSetupContent;
}

/**
 * Left pane of the split shell: the project folder and the display name.
 *
 * The folder is typed with completion, or chosen in the OS folder dialog when
 * the desktop shell offers one.
 */
export function WorkspaceSetupLocationPane({ setup }: WorkspaceSetupLocationPaneProps) {
  const locale = useLocale();

  const root = setup.rootField;
  return (
    <div className="flex min-h-0 flex-col gap-4">
      <FormSection className="flex min-h-0 flex-col" title={m.workspace_location({}, { locale })}>
        <div className="flex min-h-0 flex-col gap-4">
          <Field data-invalid={root.status === "invalid" || undefined}>
            <FieldHeader>
              <FieldLabel htmlFor="workspace-setup-root">
                {m.workspace_root_directory({}, { locale })}
                <RequiredMark />
              </FieldLabel>
            </FieldHeader>
            <DirectoryPickerInput
              aria-describedby="workspace-setup-root-hint"
              browsePending={root.browsePending}
              data-testid="workspace-setup-root-input"
              disabled={setup.submissionMode !== null}
              id="workspace-setup-root"
              invalid={root.status === "invalid"}
              onBrowse={root.browse}
              onValueChange={root.onValueChange}
              placeholder="~/code/checkout-platform"
              suggestions={root.suggestions}
              value={root.value}
            />
            {root.message ? (
              <FieldError data-testid="workspace-setup-root-error" id="workspace-setup-root-hint">
                {root.message}
              </FieldError>
            ) : (
              <FieldDescription id="workspace-setup-root-hint">
                {m.workspace_sessions_read_and_write_inside_this_folder_it({}, { locale })}
              </FieldDescription>
            )}
          </Field>

          <Field>
            <FieldHeader>
              <FieldLabel htmlFor="workspace-setup-name">
                {m.workspace_display_name({}, { locale })}
              </FieldLabel>
              <HelpTip label={m.workspace_about_display_name({}, { locale })}>
                {m.workspace_defaults_to_the_folder_name({}, { locale })}
              </HelpTip>
            </FieldHeader>
            <Input
              data-testid="workspace-setup-name-input"
              disabled={setup.submissionMode !== null}
              id="workspace-setup-name"
              onChange={event => setup.setName(event.target.value)}
              placeholder={m.workspace_checkout_platform({}, { locale })}
              value={setup.draft.name}
            />
          </Field>
        </div>
      </FormSection>
    </div>
  );
}
