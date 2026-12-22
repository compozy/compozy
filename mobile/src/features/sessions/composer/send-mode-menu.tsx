import type { PromptSendMode } from "@compozy/client-core";
import * as m from "@compozy/i18n/messages/mobile_composer";
import { useLocale } from "@compozy/i18n/react";
import CornerDownRight from "lucide-react-native/icons/corner-down-right";
import ListPlus from "lucide-react-native/icons/list-plus";
import Scissors from "lucide-react-native/icons/scissors";

import { Icon, type IconComponent } from "@/components/ui";

import { ComposerMenu, ComposerMenuItem } from "./composer-menu";
import { sendModeText } from "./send-feedback";

const MODE_ICON: Record<PromptSendMode, IconComponent> = {
  queue: ListPlus,
  steer: CornerDownRight,
  interrupt: Scissors,
};

/** What the message does to the running turn. A long press on "Send" opens it. */
export function SendModeMenu({
  choices,
  onChoose,
}: {
  choices: readonly PromptSendMode[];
  onChoose(mode: PromptSendMode): void;
}) {
  const locale = useLocale();
  return (
    <ComposerMenu label={m.mobile_composer_send_options({}, { locale })}>
      {choices.map(mode => {
        const { label, description } = sendModeText(mode, locale);
        return (
          <ComposerMenuItem
            key={mode}
            title={label}
            description={description}
            leading={<Icon icon={MODE_ICON[mode]} size={18} color="muted-foreground" />}
            onPress={() => onChoose(mode)}
          />
        );
      })}
    </ComposerMenu>
  );
}
