import * as m from "@compozy/i18n/messages/automation";
import { useLocale } from "@compozy/i18n/react";
import { useState } from "react";

import {
  Field,
  FieldDescription,
  FieldError,
  FieldLabel,
  Input,
  NativeSelect,
  NativeSelectOption,
  Textarea,
} from "@compozy/ui";

import {
  checkAddressValid,
  checkArgumentsText,
  checkParams,
  checkSecretLabel,
  checkSecretRefs,
  checkText,
  isCheckObject,
  parseCheckArguments,
  patchCheckParams,
} from "../../../lib/automation-precheck";
import type { CheckSecrets, CheckTool } from "../../../hooks/use-check-sources";
import type { AutomationPrecheck } from "../../../types";
import { ProjectPathField } from "../project-path-field";
import { CheckSwitchLine } from "./check-switch-line";

const MONO = "font-mono text-form-label";

interface CheckFieldsProps {
  check: AutomationPrecheck;
  onChange: (check: AutomationPrecheck) => void;
}

interface ComputerCheckFieldsProps extends CheckFieldsProps {
  /** A change of the computer removed the secret or the confirmation. */
  cleared: boolean;
}

/** A public HTTPS address, and a secret of the Vault that goes with the request. */
export function CheckAddressFields({
  check,
  cleared,
  secrets,
  onChange,
}: ComputerCheckFieldsProps & { secrets: CheckSecrets }) {
  const locale = useLocale();
  const address = checkText(check, "url");
  const secret = checkText(check, "vault_ref");
  const invalid = address !== "" && !checkAddressValid(address);
  const refs = checkSecretRefs(secrets.items, secret);
  return (
    <div className="grid grid-cols-1 gap-3 @lg/automation:grid-cols-[minmax(0,1fr)_12rem]">
      <Field data-invalid={invalid || undefined}>
        <FieldLabel htmlFor="automation-check-address">
          {m.automation_check_address({}, { locale })}
        </FieldLabel>
        <Input
          aria-describedby="automation-check-address-hint"
          aria-invalid={invalid || undefined}
          className={MONO}
          data-testid="automation-check-address"
          id="automation-check-address"
          inputMode="url"
          onChange={event => onChange(patchCheckParams(check, { url: event.target.value.trim() }))}
          placeholder={m.automation_check_address_example({}, { locale })}
          value={address}
        />
        {invalid ? (
          <FieldError id="automation-check-address-hint">
            {m.automation_check_address_invalid({}, { locale })}
          </FieldError>
        ) : (
          <FieldDescription id="automation-check-address-hint">
            {m.automation_check_address_hint({}, { locale })}
          </FieldDescription>
        )}
      </Field>
      <Field>
        <FieldLabel htmlFor="automation-check-secret">
          {m.automation_check_secret({}, { locale })}
        </FieldLabel>
        <NativeSelect
          aria-describedby={cleared ? "automation-check-secret-cleared" : undefined}
          className="w-full"
          data-testid="automation-check-secret"
          id="automation-check-secret"
          onChange={event =>
            onChange(patchCheckParams(check, { vault_ref: event.target.value || undefined }))
          }
          value={secret}
        >
          <NativeSelectOption value="">
            {m.automation_check_no_secret({}, { locale })}
          </NativeSelectOption>
          {refs.map(ref => (
            <NativeSelectOption key={ref} value={ref}>
              {checkSecretLabel(ref)}
            </NativeSelectOption>
          ))}
        </NativeSelect>
        {cleared ? (
          <FieldDescription id="automation-check-secret-cleared" role="status">
            {m.automation_check_secret_cleared({}, { locale })}
          </FieldDescription>
        ) : null}
        {secrets.isError ? (
          <FieldError>{m.automation_check_secrets_unread({}, { locale })}</FieldError>
        ) : null}
      </Field>
    </div>
  );
}

/** A file or a pattern inside the project. */
export function CheckFileFields({ check, onChange }: CheckFieldsProps) {
  const locale = useLocale();
  const path = checkText(check, "path");
  return (
    <ProjectPathField
      hint={m.automation_path_hint({}, { locale })}
      id="automation-check-path"
      label={m.automation_check_path({}, { locale })}
      onChange={next => onChange(patchCheckParams(check, { path: next }))}
      value={path}
    />
  );
}

/** One MCP tool with fixed arguments. The person confirms that the tool only reads. */
export function CheckToolFields({
  check,
  choices,
  cleared,
  onChange,
}: ComputerCheckFieldsProps & {
  /** The tools that the person can pick. Without one, they write the ID. */
  choices: readonly CheckTool[];
}) {
  const locale = useLocale();
  // The text stays as the person writes it. The check holds an object only when the text is one.
  const [args, setArgs] = useState(() => checkArgumentsText(check));
  const tool = checkText(check, "tool_id");
  const params = checkParams(check);
  const argsInvalid = !isCheckObject(params.arguments);
  const known = choices.some(item => item.tool_id === tool);
  return (
    <>
      <Field>
        <FieldLabel htmlFor="automation-check-tool">
          {m.automation_check_tool({}, { locale })}
        </FieldLabel>
        {choices.length > 0 ? (
          <NativeSelect
            className="w-full"
            data-testid="automation-check-tool"
            id="automation-check-tool"
            onChange={event =>
              onChange(patchCheckParams(check, { tool_id: event.target.value, read_only: false }))
            }
            value={tool}
          >
            <NativeSelectOption disabled value="">
              {m.automation_check_choose_tool({}, { locale })}
            </NativeSelectOption>
            {tool !== "" && !known ? (
              <NativeSelectOption value={tool}>{tool}</NativeSelectOption>
            ) : null}
            {choices.map(item => (
              <NativeSelectOption key={item.tool_id} value={item.tool_id}>
                {item.server ? `${item.server}: ${item.title}` : item.title}
              </NativeSelectOption>
            ))}
          </NativeSelect>
        ) : (
          <Input
            className={MONO}
            data-testid="automation-check-tool"
            id="automation-check-tool"
            onChange={event =>
              onChange(
                patchCheckParams(check, { tool_id: event.target.value.trim(), read_only: false })
              )
            }
            placeholder="mcp__server__tool"
            value={tool}
          />
        )}
      </Field>
      <Field data-invalid={argsInvalid || undefined}>
        <FieldLabel htmlFor="automation-check-arguments">
          {m.automation_check_arguments({}, { locale })}
        </FieldLabel>
        <Textarea
          aria-describedby={argsInvalid ? "automation-check-arguments-error" : undefined}
          aria-invalid={argsInvalid || undefined}
          className={`min-h-16 ${MONO}`}
          data-testid="automation-check-arguments"
          id="automation-check-arguments"
          onChange={event => {
            setArgs(event.target.value);
            onChange(
              patchCheckParams(check, { arguments: parseCheckArguments(event.target.value) })
            );
          }}
          spellCheck={false}
          value={args}
        />
        {argsInvalid ? (
          <FieldError id="automation-check-arguments-error">
            {m.automation_check_arguments_invalid({ example: "{}" }, { locale })}
          </FieldError>
        ) : null}
      </Field>
      <CheckSwitchLine
        checked={params.read_only === true}
        hint={
          cleared
            ? m.automation_check_read_only_cleared({}, { locale })
            : m.automation_check_read_only_hint({}, { locale })
        }
        id="automation-check-read-only"
        label={m.automation_check_read_only({}, { locale })}
        onChange={readOnly => onChange(patchCheckParams(check, { read_only: readOnly }))}
      />
    </>
  );
}
