import type { PromptSendMode } from "@compozy/client-core";
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_composer";
import { useLocale } from "@compozy/i18n/react";
import ArrowUp from "lucide-react-native/icons/arrow-up";
import Check from "lucide-react-native/icons/check";
import X from "lucide-react-native/icons/x";
import { Pressable, View } from "react-native";

import { Icon } from "@/components/ui";
import { cn } from "@/lib/cn";

import { sendModeText } from "./send-feedback";

export interface SendButtonProps {
  enabled: boolean;
  /** A tap saves an edit and sends nothing. */
  saves?: boolean;
  /** The ways to send while a turn runs. Without one, a long press sends like a tap. */
  choices: readonly PromptSendMode[];
  /** The menu with the choices is open, so the button closes it. */
  choosing: boolean;
  onSend(mode?: PromptSendMode): void;
  onOpenChoices(): void;
  onCloseChoices(): void;
}

export function SendButton({
  enabled,
  saves = false,
  choices,
  choosing,
  onSend,
  onOpenChoices,
  onCloseChoices,
}: SendButtonProps) {
  const locale = useLocale();
  const canChoose = enabled && choices.length > 0;
  return (
    <Pressable
      className="size-11 items-center justify-center active:opacity-70"
      accessibilityRole="button"
      accessibilityLabel={buttonLabel({ saves, choosing }, locale)}
      accessibilityState={{ disabled: !enabled }}
      accessibilityHint={
        canChoose && !choosing ? m.mobile_composer_send_options_hint({}, { locale }) : undefined
      }
      accessibilityActions={
        canChoose
          ? choices.map(mode => ({ name: mode, label: sendModeText(mode, locale).label }))
          : undefined
      }
      onAccessibilityAction={({ nativeEvent }) => {
        const mode = choices.find(choice => choice === nativeEvent.actionName);
        if (mode) onSend(mode);
      }}
      disabled={!enabled}
      onPress={choosing ? onCloseChoices : () => onSend()}
      // It stays set while the choices are open. Without it, the release of the same long press
      // counts as a tap and closes them.
      onLongPress={canChoose ? onOpenChoices : undefined}
    >
      <ButtonFace enabled={enabled} saves={saves} choosing={choosing} />
    </Pressable>
  );
}

type ButtonState = Required<Pick<SendButtonProps, "enabled" | "saves" | "choosing">>;

function buttonLabel({ saves, choosing }: Omit<ButtonState, "enabled">, locale: Locale): string {
  if (choosing) return m.mobile_composer_close_send_options({}, { locale });
  return saves
    ? m.mobile_composer_save_message({}, { locale })
    : m.mobile_composer_send({}, { locale });
}

function ButtonFace({ enabled, saves, choosing }: ButtonState) {
  return (
    <View
      className={cn(
        "size-9 items-center justify-center rounded-pill",
        enabled && !choosing ? "bg-primary" : "bg-surface-2"
      )}
    >
      <Icon
        icon={choosing ? X : saves ? Check : ArrowUp}
        size={19}
        color={choosing ? "foreground" : enabled ? "primary-foreground" : "subtle"}
      />
    </View>
  );
}
