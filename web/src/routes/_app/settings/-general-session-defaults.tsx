import * as m from "@compozy/i18n/messages/web_routes";
import { useLocale } from "@compozy/i18n/react";
import { useId } from "react";

import { RuntimeSelector, type RuntimeSelectorValue } from "@/systems/runtime";
import { useSmoothStreamingPreference } from "@/systems/session";
import {
  personaConfigWithRuntime,
  sessionDefaultsRuntimeValue,
  SettingRow,
  SettingsGroup,
  type SettingsRuntimeCatalog,
  type useSettingsPersonaPage,
} from "@/systems/settings";
import { Button, Input, Switch } from "@compozy/ui";

type PersonaPageModel = ReturnType<typeof useSettingsPersonaPage>;

const AUTOMATIC_RUNTIME: RuntimeSelectorValue = { provider: "", model: "", reasoning_effort: "" };

// Client-local presentation preference (ADR-008, S10): stored per browser,
// never a daemon key, so it lives outside the persona draft and the save bar.
function SmoothStreamingSetting() {
  const locale = useLocale();

  const smoothStreaming = useSmoothStreamingPreference();
  return (
    <SettingRow
      control={
        <Switch
          aria-label={m.web_routes_smooth_streaming({}, { locale })}
          checked={smoothStreaming.enabled}
          data-testid="settings-page-general-smooth-streaming"
          onCheckedChange={checked => smoothStreaming.setEnabled(checked === true)}
        />
      }
      label={m.web_routes_smooth_streaming({}, { locale })}
    />
  );
}

/**
 * What a new session starts with when nothing picks otherwise: the profile's
 * default agent and runtime (`[defaults]`), plus this browser's streaming
 * preference. The persona draft shares the General save bar.
 */
export function SessionDefaultsGroup({
  persona,
  runtime,
  disabled,
}: {
  persona: PersonaPageModel;
  runtime: SettingsRuntimeCatalog;
  disabled: boolean;
}) {
  const locale = useLocale();

  const runtimeLabelId = `${useId().replace(/:/g, "")}-runtime-label`;
  const { draft, setDraft } = persona;
  if (draft === null) return null;

  const value = sessionDefaultsRuntimeValue(draft);
  const setRuntime = (next: RuntimeSelectorValue) =>
    setDraft(current => (current === null ? current : personaConfigWithRuntime(current, next)));

  return (
    <SettingsGroup
      data-testid="settings-page-general-session-defaults"
      description={
        <span data-testid="settings-page-general-session-defaults-scope">
          {m.web_routes_new_sessions_in_the({}, { locale })}{" "}
          <span className="font-medium text-muted-foreground">{persona.profileName}</span>
          {m.web_routes_profile_start_with_these({}, { locale })}
        </span>
      }
      title={m.web_routes_session_defaults({}, { locale })}
    >
      <SettingRow
        control={
          <Input
            className="w-52"
            data-testid="settings-page-general-default-agent"
            disabled={disabled}
            onChange={event => {
              const agent = event.currentTarget.value;
              setDraft(current => (current === null ? current : { ...current, agent }));
            }}
            value={draft.agent}
          />
        }
        label={m.web_routes_agent({}, { locale })}
      />
      <SettingRow
        data-testid="settings-page-general-default-runtime"
        help={m.web_routes_provider_model_and_reasoning_effort_for_new_sessions({}, { locale })}
        label={<span id={runtimeLabelId}>{m.web_routes_model({}, { locale })}</span>}
        helpLabel={m.web_routes_about_model({}, { locale })}
        control={
          <div className="flex flex-wrap items-center gap-2">
            {value.provider ? (
              <Button
                data-testid="settings-page-general-default-runtime-clear"
                disabled={disabled}
                onClick={() => setRuntime(AUTOMATIC_RUNTIME)}
                size="sm"
                type="button"
                variant="ghost"
              >
                {m.web_routes_use_automatic({}, { locale })}
              </Button>
            ) : null}
            {value.provider && (value.model || value.reasoning_effort) ? (
              <Button
                data-testid="settings-page-general-provider-default"
                disabled={disabled}
                onClick={() => setRuntime({ ...AUTOMATIC_RUNTIME, provider: value.provider })}
                size="sm"
                type="button"
                variant="ghost"
              >
                {m.web_routes_use_provider_default({}, { locale })}
              </Button>
            ) : null}
            <RuntimeSelector
              ariaLabelledby={runtimeLabelId}
              disabled={disabled || runtime.providers.length === 0}
              loading={runtime.loading}
              modelPlaceholder={
                value.provider
                  ? m.web_routes_provider_default({}, { locale })
                  : m.web_routes_automatic_recommended({}, { locale })
              }
              models={runtime.models}
              onChange={setRuntime}
              onRefreshCatalog={runtime.refresh}
              providers={runtime.providers}
              refreshing={runtime.refreshing}
              triggerTestId="settings-page-general-default-runtime-select"
              value={value}
              variant="small"
              {...(runtime.catalogError ? { catalogStatus: runtime.catalogError } : {})}
            />
          </div>
        }
      />
      <SmoothStreamingSetting />
    </SettingsGroup>
  );
}
