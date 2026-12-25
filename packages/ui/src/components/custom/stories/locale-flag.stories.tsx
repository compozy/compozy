import { localeNames, locales } from "@compozy/i18n";
import type { Meta, StoryObj } from "@storybook/react-vite";

import { LocaleFlag, type LocaleFlagSize } from "../locale-flag";

const meta: Meta<typeof LocaleFlag> = {
  title: "components/custom/LocaleFlag",
  component: LocaleFlag,
  parameters: {
    layout: "centered",
    docs: {
      description: {
        component:
          "Crisp 4:3 country flag mark for supported CompozyOS display locales (`en` → United States, `pt-BR` → Brazil), framed with a subtle inset hairline so white stripes hold their edge on both themes.",
      },
    },
  },
};

export default meta;
type Story = StoryObj<typeof meta>;

export const Default: Story = {
  args: { locale: "en", size: "md" },
};

const SIZES: readonly LocaleFlagSize[] = ["sm", "md", "lg"];

export const AllLocalesAndSizes: Story = {
  args: { locale: "en" },
  render: () => (
    <div className="flex flex-col gap-4 rounded-lg bg-popover p-4 text-fg shadow-pop">
      {SIZES.map(size => (
        <div key={size} className="flex items-center gap-4">
          <span className="w-8 font-mono text-micro text-subtle">{size}</span>
          {locales.map(locale => (
            <div key={locale} className="flex items-center gap-2">
              <LocaleFlag locale={locale} size={size} />
              <span className="text-small-body text-fg">{localeNames[locale]}</span>
            </div>
          ))}
        </div>
      ))}
    </div>
  ),
};
