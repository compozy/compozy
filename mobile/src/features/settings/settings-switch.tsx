import { Platform, Switch } from "react-native";

import { useThemeColor } from "@/theme/use-theme-color";

/** The system switch in the token colors. `label` names it, because the row text is separate. */
export function SettingsSwitch({
  label,
  value,
  disabled = false,
  onChange,
}: {
  label: string;
  value: boolean;
  disabled?: boolean;
  onChange(next: boolean): void;
}) {
  const track = useThemeColor("success");
  const trackOff = useThemeColor("line-strong");
  const thumb = useThemeColor("knob");
  return (
    <Switch
      value={value}
      disabled={disabled}
      onValueChange={onChange}
      accessibilityLabel={label}
      trackColor={{ true: track, false: trackOff }}
      thumbColor={Platform.OS === "android" ? thumb : undefined}
      style={disabled ? { opacity: 0.5 } : undefined}
    />
  );
}
