import { createClientId } from "@/lib/client-id";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/settings_forms";
import { Button, Input, Switch } from "@compozy/ui";
import {
  MAX_TEAM_MEMBERS,
  type AlwaysOnConfig,
  type AlwaysOnDraft,
  type AlwaysOnPanel,
} from "../lib/always-on-settings";
import { SettingsGroup } from "./settings-group";
import { SettingRow } from "./setting-row";
import { SettingsAdvancedFold } from "./settings-advanced-fold";

interface Props {
  panel: AlwaysOnPanel;
  draft: AlwaysOnDraft;
  config: AlwaysOnConfig;
  errors: Record<string, string>;
  disabled?: boolean;
  limitReached?: boolean;
  onChange: (next: AlwaysOnDraft) => void;
}

export function AlwaysOnSettingsView(props: Props) {
  if (props.panel === "inspection") return <InspectionSettings {...props} />;
  if (props.panel === "notifications") return <ReminderSettings {...props} />;
  return <AgentDefaults {...props} />;
}

function InspectionSettings({ config, draft, errors, disabled, onChange }: Props) {
  const locale = useLocale();
  const { patterns } = draft;
  return (
    <SettingsGroup
      title={m.settings_forms_ao_inspection({}, { locale })}
      description={m.settings_forms_ao_inspection_help({}, { locale })}
      action={
        <Button
          size="sm"
          variant="outline"
          type="button"
          disabled={disabled}
          onClick={() =>
            onChange({ ...draft, patterns: [...patterns, { id: createClientId(), value: "" }] })
          }
        >
          {m.settings_forms_ao_add({}, { locale })}
        </Button>
      }
    >
      <SettingsAdvancedFold
        bare
        data-testid="inspection-builtins"
        label={m.settings_forms_ao_builtins({}, { locale })}
      >
        <ul className="flex flex-wrap gap-x-4 gap-y-2 px-4 pb-4 font-mono text-mono-id text-muted-foreground">
          {config.inspection_builtins.map(name => (
            <li key={name}>{name}</li>
          ))}
        </ul>
      </SettingsAdvancedFold>
      {patterns.map((pattern, i) => {
        const label = m.settings_forms_ao_pattern({ number: i + 1 }, { locale });
        const id = `inspection-${i}`;
        const error = errors[`pattern-${i}`];
        return (
          <SettingRow
            key={pattern.id}
            data-testid={id}
            label={label}
            description={
              pattern.value === pattern.initialValue
                ? m.settings_forms_ao_file({}, { locale })
                : undefined
            }
            error={error}
            control={
              <>
                <Input
                  className="w-56 min-w-0 font-mono"
                  aria-label={label}
                  aria-invalid={Boolean(error)}
                  aria-describedby={error ? `${id}-error` : undefined}
                  value={pattern.value}
                  disabled={disabled}
                  onChange={e =>
                    onChange({
                      ...draft,
                      patterns: patterns.map(row =>
                        row.id === pattern.id ? { ...row, value: e.target.value } : row
                      ),
                    })
                  }
                />
                <Button
                  type="button"
                  size="sm"
                  variant="ghost"
                  disabled={disabled}
                  aria-label={m.settings_forms_ao_remove_pattern({ number: i + 1 }, { locale })}
                  onClick={() =>
                    onChange({ ...draft, patterns: patterns.filter(row => row.id !== pattern.id) })
                  }
                >
                  {m.settings_forms_remove({}, { locale })}
                </Button>
              </>
            }
          />
        );
      })}
    </SettingsGroup>
  );
}

function ReminderSettings({ config, draft, errors, disabled, onChange }: Props) {
  const locale = useLocale();
  const { delays } = draft;
  return (
    <SettingsGroup
      title={m.settings_forms_ao_reminders({}, { locale })}
      description={
        config.push_enabled
          ? m.settings_forms_ao_phones({}, { locale })
          : m.settings_forms_ao_push_off({}, { locale })
      }
      action={
        delays.length < 2 ? (
          <Button
            type="button"
            size="sm"
            variant="outline"
            disabled={disabled}
            onClick={() =>
              onChange({
                ...draft,
                delays: [...delays, { id: createClientId(), value: delays.length ? "4h" : "15m" }],
              })
            }
          >
            {m.settings_forms_ao_add_reminder({}, { locale })}
          </Button>
        ) : null
      }
    >
      <SettingRow
        label={m.settings_forms_ao_phone_notices({}, { locale })}
        description={m.settings_forms_ao_phone_notices_help({}, { locale })}
        control={
          <Switch
            checked={draft.phoneNotices}
            disabled={disabled}
            onCheckedChange={phoneNotices => onChange({ ...draft, phoneNotices })}
          />
        }
      />
      {delays.map((delay, i) => {
        const label =
          i === 0
            ? m.settings_forms_ao_first({}, { locale })
            : m.settings_forms_ao_second({}, { locale });
        const error = errors[`delay-${i}`];
        return (
          <SettingRow
            key={delay.id}
            data-testid={`reminder-${i}`}
            label={label}
            error={error}
            help={m.settings_forms_ao_delay_help({}, { locale })}
            control={
              <>
                <Input
                  className="w-28"
                  aria-label={label}
                  aria-invalid={Boolean(error)}
                  aria-describedby={error ? `reminder-${i}-error` : undefined}
                  disabled={disabled}
                  value={delay.value}
                  onChange={e =>
                    onChange({
                      ...draft,
                      delays: delays.map(row =>
                        row.id === delay.id ? { ...row, value: e.target.value } : row
                      ),
                    })
                  }
                />
                <Button
                  type="button"
                  variant="ghost"
                  size="sm"
                  disabled={disabled}
                  aria-label={m.settings_forms_ao_remove_reminder({ number: i + 1 }, { locale })}
                  onClick={() =>
                    onChange({ ...draft, delays: delays.filter(row => row.id !== delay.id) })
                  }
                >
                  {m.settings_forms_remove({}, { locale })}
                </Button>
              </>
            }
          />
        );
      })}
      <SettingRow
        label={m.settings_forms_ao_quiet({}, { locale })}
        description={m.settings_forms_ao_quiet_help({}, { locale })}
        error={errors.quiet}
        control={
          <Input
            className="w-40"
            disabled={disabled}
            value={draft.quiet}
            placeholder="22:00-08:00"
            onChange={e => onChange({ ...draft, quiet: e.target.value })}
          />
        }
      />
    </SettingsGroup>
  );
}

const INPUT_MODE = {
  tokens: "numeric",
  usd: "decimal",
  expiry: "text",
  moveSize: "decimal",
  moveTimeout: "text",
  members: "numeric",
  notices: "numeric",
} as const;

function AgentDefaults({ draft, disabled, limitReached, onChange, errors }: Props) {
  const locale = useLocale();
  const field = (name: keyof typeof INPUT_MODE, label: string, description: string) => (
    <SettingRow
      label={label}
      description={description}
      error={errors[name]}
      control={
        <Input
          className="w-40"
          disabled={disabled}
          value={draft[name]}
          inputMode={INPUT_MODE[name]}
          onChange={e => onChange({ ...draft, [name]: e.target.value })}
        />
      }
    />
  );
  const toggle = (
    name: "swarm" | "delivery" | "suggestions" | "tidy",
    label: string,
    description: string
  ) => (
    <SettingRow
      label={label}
      description={description}
      control={
        <Switch
          checked={draft[name]}
          disabled={disabled}
          onCheckedChange={checked => onChange({ ...draft, [name]: checked })}
        />
      }
    />
  );
  return (
    <SettingsGroup
      title={m.settings_forms_ao_title({}, { locale })}
      description={limitReached ? m.settings_forms_ao_limit({}, { locale }) : undefined}
    >
      {field(
        "tokens",
        m.settings_forms_ao_tokens({}, { locale }),
        m.settings_forms_ao_limit_help({}, { locale })
      )}
      {field(
        "usd",
        m.settings_forms_ao_usd({}, { locale }),
        m.settings_forms_ao_limit_help({}, { locale })
      )}
      {field(
        "notices",
        m.settings_forms_ao_notices({}, { locale }),
        m.settings_forms_ao_notices_help({}, { locale })
      )}
      {field(
        "expiry",
        m.settings_forms_ao_expiry({}, { locale }),
        m.settings_forms_ao_expiry_help({}, { locale })
      )}
      {toggle(
        "delivery",
        m.settings_forms_ao_delivery({}, { locale }),
        m.settings_forms_ao_delivery_help({}, { locale })
      )}
      {toggle(
        "suggestions",
        m.settings_forms_ao_suggest({}, { locale }),
        m.settings_forms_ao_suggest_help({}, { locale })
      )}
      {toggle(
        "tidy",
        m.settings_forms_ao_tidy({}, { locale }),
        m.settings_forms_ao_tidy_help({}, { locale })
      )}
      {toggle(
        "swarm",
        m.settings_forms_ao_swarm({}, { locale }),
        m.settings_forms_ao_swarm_help({}, { locale })
      )}
      {field(
        "members",
        m.settings_forms_ao_members({}, { locale }),
        m.settings_forms_ao_members_help({ max: MAX_TEAM_MEMBERS }, { locale })
      )}
      {draft.moveSize !== undefined &&
        field(
          "moveSize",
          m.settings_forms_ao_move_size({}, { locale }),
          m.settings_forms_ao_move_size_help({}, { locale })
        )}
      {draft.moveTimeout !== undefined &&
        field(
          "moveTimeout",
          m.settings_forms_ao_move_timeout({}, { locale }),
          m.settings_forms_ao_move_timeout_help({}, { locale })
        )}
    </SettingsGroup>
  );
}
