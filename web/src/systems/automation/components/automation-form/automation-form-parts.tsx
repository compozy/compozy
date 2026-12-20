import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/automation";
import { useLocale } from "@compozy/i18n/react";
import { Check, Eye } from "@compozy/ui/icons";

import {
  Alert,
  AlertDescription,
  Button,
  EntityDialogFooter,
  Field,
  FieldError,
  FieldLabel,
  Input,
} from "@compozy/ui";

import { AutomationFormSection } from "./automation-form-section";
import { ProfileDestinationChip } from "@/systems/profiles";
import { destinationCopy } from "@/systems/workspace";

/** 01 Name, with the daemon's name conflict on the field. */
export function AutomationNameSection({
  error,
  name,
  onName,
}: {
  error: string | null;
  name: string;
  onName: (name: string) => void;
}) {
  const locale = useLocale();

  const invalid = error ? true : undefined;
  return (
    <AutomationFormSection
      data-testid="automation-form-name"
      description={m.automation_how_youll_find_it_in_the_list({}, { locale })}
      number={1}
      title={m.automation_name({}, { locale })}
    >
      <Field data-invalid={invalid}>
        <FieldLabel className="sr-only" htmlFor="automation-name">
          {m.automation_automation_name({}, { locale })}
        </FieldLabel>
        <Input
          aria-invalid={invalid}
          className="font-mono"
          data-testid="automation-name-input"
          id="automation-name"
          onChange={event => onName(event.target.value)}
          placeholder={m.automation_morning_digest({}, { locale })}
          value={name}
        />
        {error ? <FieldError>{error}</FieldError> : null}
      </Field>
    </AutomationFormSection>
  );
}

/** A save error that isn't about one field. */
export function AutomationFormErrorAlert({ error }: { error: string | null | undefined }) {
  if (!error) return null;
  return (
    <div className="shrink-0 px-5 pb-4">
      <Alert data-testid="automation-form-error" role="alert" variant="destructive">
        <AlertDescription>{error}</AlertDescription>
      </Alert>
    </div>
  );
}

function primaryLabel(isPending: boolean, mode: "create" | "edit", locale = getLocale()): string {
  if (isPending) return m.automation_saving({}, { locale });
  return mode === "create"
    ? m.automation_create_automation({}, { locale })
    : m.automation_save_changes({}, { locale });
}

interface AutomationFormFooterProps {
  destination: string | null;
  isPending: boolean;
  mode: "create" | "edit";
  onCancel: () => void;
  onTogglePreview: () => void;
  previewing: boolean;
  profileDestination?: string | null;
  ready: boolean;
}

/** Production footer order: preview toggle · destination statement · Cancel · primary. */
export function AutomationFormFooter({
  destination,
  isPending,
  mode,
  onCancel,
  onTogglePreview,
  previewing,
  profileDestination,
  ready,
}: AutomationFormFooterProps) {
  const locale = useLocale();

  const creating = mode === "create";
  return (
    <EntityDialogFooter
      hint={
        <AutomationDestinationNote
          destination={destination}
          mode={mode}
          profileDestination={creating ? profileDestination : null}
        />
      }
      isSaving={isPending}
      leading={
        <Button
          aria-pressed={previewing}
          data-testid="automation-preview-toggle"
          onClick={onTogglePreview}
          size="sm"
          type="button"
          variant="ghost"
        >
          <Eye aria-hidden="true" className="size-3.5" />
          {previewing
            ? m.automation_back_to_form({}, { locale })
            : m.automation_show_preview({}, { locale })}
        </Button>
      }
      onCancel={onCancel}
      primaryDisabled={!ready}
      primaryIcon={creating ? Check : undefined}
      primaryLabel={primaryLabel(isPending, mode, locale)}
      primaryTestId="automation-form-submit"
      primaryType="submit"
    />
  );
}

/** `Creates in checkout-api.` · `Creates in User.` · `Saves to checkout-api.` */
function AutomationDestinationNote({
  destination,
  mode,
  profileDestination,
}: {
  destination: string | null;
  mode: "create" | "edit";
  profileDestination?: string | null;
}) {
  const locale = useLocale();

  // No project is the User scope (COPY.md): the word is "User", never "Global".
  const place = (
    <span className="font-medium text-fg">{destination ?? destinationCopy(locale).user}</span>
  );
  const text =
    mode === "edit" ? (
      <>
        {m.automation_saves_to({}, { locale })} {place}.
      </>
    ) : (
      <>
        {m.automation_creates_in({}, { locale })} {place}.
      </>
    );
  return (
    <span className="inline-flex max-w-full flex-wrap items-center gap-1.5">
      <span className="text-form-hint text-muted-foreground" data-testid="automation-destination">
        {text}
      </span>
      {profileDestination ? <ProfileDestinationChip profile={profileDestination} /> : null}
    </span>
  );
}
