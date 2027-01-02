import * as m from "@compozy/i18n/messages/mobile_credentials";
import { useLocale } from "@compozy/i18n/react";
import { View } from "react-native";

import { CodeBlock, Text } from "@/components/ui";
import type { RequestSubject, SubjectUse } from "@/data/credential-subject";

import { durationText, fieldText, fieldsByItem, requestTitle, targetText } from "./credential-copy";
import { TextWithName } from "./credential-text";
import { visibleCommand, visibleText } from "./visible-text";

/**
 * The item, its fields, and where each value goes. A screen reader says it as one text together
 * with the scope, so the person hears what the approval gives before the command.
 */
export function RequestFields({ subject, scope }: { subject: RequestSubject; scope: string }) {
  const locale = useLocale();
  const items = fieldsByItem(subject);
  const spoken = [
    requestTitle(subject, locale),
    ...items.flatMap(({ vault, item, fields }) => [
      `${visibleText(item)}, ${visibleText(vault)}`,
      ...fields.map(field => `${fieldText(field, locale)} ${targetText(field, locale)}`),
    ]),
    scope,
  ];
  return (
    <View accessible accessibilityLabel={spoken.join(". ")} className="gap-3">
      <TextWithName variant="item" weight="normal">
        {mark => requestTitle(subject, locale, mark)}
      </TextWithName>
      {items.map(({ key, vault, item, fields }) => (
        <View key={key} className="gap-1.5 rounded-lg bg-surface-2 px-3.25 py-2.5">
          <Text variant="meta" weight="medium">
            {visibleText(item)}
            <Text variant="meta" tone="muted">
              {` · ${visibleText(vault)}`}
            </Text>
          </Text>
          {fields.map((field, index) => (
            // react-doctor-disable-next-line react-doctor/no-array-index-as-key -- The fields of a signed request never change or move, and one field can occur two times when its value goes to two places.
            <View key={index} className="gap-0.5">
              <Text variant="callout">{fieldText(field, locale)}</Text>
              <Text variant="meta" tone="muted">
                {targetText(field, locale)}
              </Text>
            </View>
          ))}
        </View>
      ))}
    </View>
  );
}

/**
 * The complete command, or the prompt that gets the value. Nothing is cut, and long lines wrap: a
 * person must not approve text that continues past the edge of the screen.
 */
export function RequestUse({ subject }: { subject: RequestSubject }) {
  return subject.use.kind === "command" ? (
    <Command use={subject.use} computer={subject.computer} />
  ) : (
    <Prompt use={subject.use} computer={subject.computer} />
  );
}

function Label({ children }: { children: string }) {
  return (
    <Text variant="caption" tone="muted" weight="medium">
      {children}
    </Text>
  );
}

function Command({
  use: { command, args, cwd, env },
  computer,
}: {
  use: Extract<SubjectUse, { kind: "command" }>;
  computer: string;
}) {
  const locale = useLocale();
  const variables = env.map(({ name, value }) => `${visibleText(name)}=${visibleText(value)}`);
  const place = { folder: visibleText(cwd), computer: visibleText(computer) };
  return (
    <View className="gap-1.5">
      <Label>{m.mobile_credentials_runs({}, { locale })}</Label>
      <CodeBlock wrap code={visibleCommand(command, args)} />
      {variables.length > 0 && (
        <>
          <Label>{m.mobile_credentials_with({}, { locale })}</Label>
          <CodeBlock wrap code={variables.join("\n")} />
        </>
      )}
      <Text variant="meta" tone="muted">
        {m.mobile_credentials_in_folder(place, { locale })}
      </Text>
    </View>
  );
}

function Prompt({
  use: { program, excerpt, terminalId },
  computer,
}: {
  use: Extract<SubjectUse, { kind: "prompt" }>;
  computer: string;
}) {
  const locale = useLocale();
  const place = { terminal: visibleText(terminalId), computer: visibleText(computer) };
  return (
    <View className="gap-1.5">
      <Label>
        {m.mobile_credentials_answers_prompt({ program: visibleText(program) }, { locale })}
      </Label>
      {excerpt !== "" && <CodeBlock wrap code={visibleText(excerpt)} />}
      <Text variant="meta" tone="muted">
        {m.mobile_credentials_in_terminal(place, { locale })}
      </Text>
    </View>
  );
}

/** Why the request exists. Quotes mark the text of an agent. The operator gets a plain sentence. */
export function RequestPurpose({ subject }: { subject: RequestSubject }) {
  const locale = useLocale();
  const { purpose, askedByOperator, askedSeconds } = subject;
  const duration = durationText(askedSeconds, locale);
  return (
    <View className="gap-1">
      {!askedByOperator && <Label>{m.mobile_credentials_agent_says({}, { locale })}</Label>}
      <Text variant="callout">
        {askedByOperator
          ? m.mobile_credentials_you_ran_again({}, { locale })
          : m.mobile_credentials_quoted({ text: visibleText(purpose) }, { locale })}
      </Text>
      {askedSeconds > 0 && (
        <Text variant="meta" tone="muted">
          {m.mobile_credentials_asked_for({ duration }, { locale })}
        </Text>
      )}
    </View>
  );
}
