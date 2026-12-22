import * as m from "@compozy/i18n/messages/mobile_composer";
import { useLocale } from "@compozy/i18n/react";

import { ComposerMenu, ComposerMenuItem } from "./composer-menu";
import { commandToken, type SlashCommand } from "./slash-commands";

/** The agent's commands that match the text after "/". */
export function SlashMenu({
  commands,
  onPick,
}: {
  commands: readonly SlashCommand[];
  onPick(command: SlashCommand): void;
}) {
  const locale = useLocale();
  return (
    <ComposerMenu label={m.mobile_composer_commands({}, { locale })}>
      {commands.map((command, index) => (
        <ComposerMenuItem
          key={command.name}
          code
          active={index === 0}
          title={commandToken(command)}
          description={command.description}
          onPress={() => onPick(command)}
        />
      ))}
    </ComposerMenu>
  );
}
