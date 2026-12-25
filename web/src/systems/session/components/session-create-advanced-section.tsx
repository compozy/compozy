import * as m from "@compozy/i18n/messages/session_dialogs";
import { useLocale } from "@compozy/i18n/react";
import { Field, FieldError, FieldLabel, Input, Skeleton, SkeletonRegion } from "@compozy/ui";

import { SessionEnvironmentField } from "./session-environment-field";

interface SessionCreateAdvancedSectionProps {
  sessionName: string;
  onSessionNameChange: (next: string) => void;
  isSubmitting: boolean;
  /** Absent when the selected workspace is not git-backed — there is nothing to choose. */
  environment?: React.ComponentProps<typeof SessionEnvironmentField>;
  environmentListingState: "loading" | "ready" | "error" | "unsupported";
  environmentListingError?: string;
}

function SessionCreateAdvancedSection({
  sessionName,
  onSessionNameChange,
  isSubmitting,
  environment,
  environmentListingState,
  environmentListingError,
}: SessionCreateAdvancedSectionProps) {
  const locale = useLocale();

  return (
    <>
      {environment ? (
        <SessionEnvironmentField {...environment} disabled={isSubmitting || environment.disabled} />
      ) : environmentListingState === "loading" ? (
        <Field>
          <FieldLabel>{m.session_dialogs_environment({}, { locale })}</FieldLabel>
          <SkeletonRegion label={m.session_dialogs_loading_environments({}, { locale })}>
            <Skeleton className="h-input w-full rounded-md" />
          </SkeletonRegion>
        </Field>
      ) : environmentListingState === "error" ? (
        <Field data-invalid="">
          <FieldLabel>{m.session_dialogs_environment({}, { locale })}</FieldLabel>
          <FieldError>
            {environmentListingError ||
              m.session_dialogs_environments_could_not_be_loaded({}, { locale })}
          </FieldError>
        </Field>
      ) : null}

      <Field>
        <FieldLabel htmlFor="session-create-name">
          {m.session_dialogs_session_name({}, { locale })}
        </FieldLabel>
        <Input
          data-testid="session-create-name-input"
          disabled={isSubmitting}
          id="session-create-name"
          onChange={event => onSessionNameChange(event.target.value)}
          placeholder={m.session_dialogs_investigate_checkout_latency({}, { locale })}
          value={sessionName}
        />
      </Field>
    </>
  );
}

export { SessionCreateAdvancedSection };
