import * as m from "@compozy/i18n/messages/credentials";
import { useLocale } from "@compozy/i18n/react";
import { Dock } from "@compozy/ui";

import {
  commandLine,
  credentialFieldText,
  credentialItemGroups,
  visibleLines,
  visibleText,
  type CredentialRequestSubject,
} from "@/systems/credentials";

type SubjectField = CredentialRequestSubject["fields"][number];
type SubjectUse = CredentialRequestSubject["use"];

function Destination({ bind }: { bind: SubjectField["bind"] }) {
  const locale = useLocale();
  if ("env" in bind)
    return (
      <>
        {m.credentials_to_env({}, { locale })} <code>{visibleText(bind.env)}</code>
      </>
    );
  return "stdin" in bind
    ? m.credentials_to_stdin({}, { locale })
    : m.credentials_to_prompt({}, { locale });
}

/** The fields under the vault and the item that they come from, each with where it goes. */
export function CredentialFields({ fields }: { fields: readonly SubjectField[] }) {
  const locale = useLocale();
  return (
    <Dock.Body className="flex flex-col gap-2">
      {credentialItemGroups(fields).map(group => (
        <section aria-label={`${group.vault} / ${group.item}`} key={group.key}>
          <h3 className="text-form-label font-medium wrap-anywhere text-subtle">
            {group.vault} / {group.item}
          </h3>
          <ul>
            {group.fields.map(field => (
              <li
                className="flex flex-wrap items-baseline gap-x-2 text-form-input text-fg [&_code]:font-mono [&_code]:text-badge"
                key={`${field.section_id}/${field.field_id}/${JSON.stringify(field.bind)}`}
              >
                <span className="wrap-anywhere">{credentialFieldText(field, locale)}</span>
                <span className="wrap-anywhere text-subtle">
                  <Destination bind={field.bind} />
                </span>
              </li>
            ))}
          </ul>
        </section>
      ))}
    </Dock.Body>
  );
}

/** What uses the values: the complete command, or the prompt that they answer. */
export function CredentialUse({ use, computer }: { use: SubjectUse; computer: string }) {
  const locale = useLocale();
  if (use.kind === "prompt")
    return (
      <Dock.Body className="flex flex-col gap-1.5">
        <p className="text-form-input text-fg-2">
          {m.credentials_answers_prompt({}, { locale })}{" "}
          <code className="font-mono text-badge">{visibleText(use.program)}</code>
        </p>
        <Dock.Pre className="max-h-none">{visibleLines(use.excerpt)}</Dock.Pre>
        <Dock.Meta className="mt-0">
          {m.credentials_in_terminal({}, { locale })} <code>{visibleText(use.terminal_id)}</code>
        </Dock.Meta>
      </Dock.Body>
    );
  const overrides = Object.entries(use.env);
  return (
    <Dock.Body className="flex flex-col gap-1.5">
      {/* Never cut: an approval signs the complete command. */}
      <Dock.Pre aria-label={m.credentials_command({}, { locale })} className="max-h-none">
        {commandLine(use.command, use.args)}
      </Dock.Pre>
      {overrides.length > 0 ? (
        <Dock.Meta className="mt-0 flex flex-wrap gap-x-2">
          {m.credentials_with({}, { locale })}
          {overrides.map(([name, value]) => (
            <code className="wrap-anywhere" key={name}>
              {visibleText(`${name}=${value}`)}
            </code>
          ))}
        </Dock.Meta>
      ) : null}
      <Dock.Meta className="mt-0 wrap-anywhere">
        {m.credentials_in_folder_on({ folder: visibleText(use.cwd), computer }, { locale })}
      </Dock.Meta>
    </Dock.Body>
  );
}
