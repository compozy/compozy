import type { Locale } from "@compozy/i18n";
import { ProseLink, ProseTable } from "./prose";
import { CodeFrame } from "./code-frame";
import { runSync } from "@mdx-js/mdx";
import * as runtime from "react/jsx-runtime";
import type { ComponentType } from "react";

import { mdxComponents, type MdxComponents } from "./mdx-components";

export interface MdxContentProps {
  locale?: Locale;
  code: string;
  components?: Partial<MdxComponents>;
}

export function MdxContent({ code, locale = "en", components }: MdxContentProps) {
  const result = runSync(code, runtime) as {
    default: ComponentType<{ components?: MdxComponents }>;
  };
  const Component = result.default;
  const localized: MdxComponents = {
    ...mdxComponents,
    a: props => <ProseLink {...props} locale={locale} />,
    table: props => <ProseTable {...props} locale={locale} />,
    pre: props => <CodeFrame {...props} locale={locale} />,
  };
  return <Component components={{ ...localized, ...components } as MdxComponents} />;
}
