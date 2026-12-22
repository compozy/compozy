import { Text, View } from "react-native";

/** The initial of the account email on the avatar plate of the desktop app. Decorative. */
export function AccountAvatar({ email }: { email: string }) {
  return (
    <View
      className="size-10.5 items-center justify-center rounded-pill bg-well"
      accessibilityElementsHidden
      importantForAccessibility="no-hide-descendants"
    >
      <Text className="font-sans text-heading font-semibold text-well-ink" allowFontScaling={false}>
        {email.trim().charAt(0).toUpperCase()}
      </Text>
    </View>
  );
}
