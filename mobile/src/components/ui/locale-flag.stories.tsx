import { localeNames, locales } from "@compozy/i18n";
import type { Meta, StoryObj } from "@storybook/react-native";
import { View } from "react-native";

import { LocaleFlag } from "./locale-flag";
import { Text } from "./text";

const meta = {
  title: "Primitives/Locale flag",
  component: LocaleFlag,
  args: { locale: "en" },
} satisfies Meta<typeof LocaleFlag>;

export default meta;
type Story = StoryObj<typeof meta>;

export const Sizes: Story = {
  render: () => (
    <View className="gap-4">
      {locales.map(locale => (
        <View key={locale} className="flex-row items-center gap-3">
          <LocaleFlag locale={locale} size="sm" />
          <LocaleFlag locale={locale} size="md" />
          <LocaleFlag locale={locale} size="lg" />
          <Text variant="callout">{localeNames[locale]}</Text>
        </View>
      ))}
    </View>
  ),
};
