import * as m from "@compozy/i18n/messages/mobile_credentials";
import { useLocale } from "@compozy/i18n/react";
import { View } from "react-native";

import { Button, Surface, Text } from "@/components/ui";

import { groupedCode, setupProblemText } from "./credential-copy";
import { TextWithName } from "./credential-text";
import { ProblemLine } from "./password-card";
import type { WaitingDevice } from "./use-waiting-devices";
import { usePressGuard } from "./use-press-guard";
import { visibleText } from "./visible-text";

/** The code that two devices show. Each device computes it, and a person compares them. */
export function ApprovalCode({ code }: { code: string }) {
  return (
    <View className="items-center rounded-lg bg-code-bg px-3.25 py-4">
      <Text
        variant="title"
        tone="strong"
        className="font-mono"
        selectable
        // A reader says each character, so a person can compare them.
        accessibilityLabel={code.split("").join(" ")}
      >
        {groupedCode(code)}
      </Text>
    </View>
  );
}

export interface ConfirmDeviceCardProps {
  waiting: WaitingDevice;
  onConfirm?(): void;
  onRefuse?(): void;
}

/** Another device asks to approve passwords. Only a device that approves can confirm it. */
export function ConfirmDeviceCard({ waiting, onConfirm, onRefuse }: ConfirmDeviceCardProps) {
  const locale = useLocale();
  const guard = usePressGuard();
  const { device, computerName, busy, problem } = waiting;
  const name = visibleText(device.name);
  return (
    <Surface onLayout={guard.hold} className="gap-3">
      <TextWithName variant="item" weight="normal">
        {mark => m.mobile_credentials_device_title({ device: mark(name) }, { locale })}
      </TextWithName>
      <Text variant="meta" tone="muted">
        {m.mobile_credentials_device_text({ computer: computerName, device: name }, { locale })}
      </Text>
      <ApprovalCode code={device.code} />
      {problem && <ProblemLine text={setupProblemText(problem, computerName, locale)} />}
      <View className="flex-row items-stretch gap-1.75 border-t border-line-soft pt-3">
        <View className="flex-1">
          <Button
            label={m.mobile_credentials_not_my_device({}, { locale })}
            variant="secondary"
            loading={busy === "refuse"}
            disabled={busy !== null}
            onPress={() => guard.press(() => onRefuse?.())}
          />
        </View>
        <View className="flex-1">
          <Button
            label={m.mobile_credentials_codes_match({}, { locale })}
            loading={busy === "confirm"}
            disabled={busy !== null}
            onPress={() => guard.press(() => onConfirm?.())}
          />
        </View>
      </View>
    </Surface>
  );
}
