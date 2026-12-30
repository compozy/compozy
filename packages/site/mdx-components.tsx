import * as m from "@compozy/i18n/messages/docs_ui";
import type { Locale } from "@compozy/i18n";
import type { ComponentProps } from "react";
import { I18nProvider } from "fumadocs-ui/contexts/i18n";
import { portugueseApiLabels } from "@/lib/openapi-translations";
import defaultMdxComponents from "fumadocs-ui/mdx";
import samples from "../../openapi/sdk-samples.json";
import { withPageDocument } from "@/lib/openapi-page-document";
import { withSDKCodeSamples, type SDKSampleManifest } from "@/lib/sdk-samples";
import {
  DocsH2,
  DocsH3,
  DocsInlineCode,
  DocsLink,
  DocsPre,
  DocsTable,
} from "@/components/docs/docs-prose";
import {
  Callout,
  GuideCard,
  GuideGrid,
  OperatorNote,
  RouteList,
  RouteRow,
  Workflow,
  WorkflowStep,
} from "@/components/docs/mdx-blocks";
import { ApiResourceGrid } from "@/components/docs/api-resource-grid";
import { GroupIndex, GroupRow } from "@/components/docs/group-index";
import { Mermaid } from "@/components/docs/mermaid";
import { PathCard, PathGrid, PathLink } from "@/components/docs/path-grid";
import { CurrentReleaseTag, InstallCommand } from "@/components/docs/release-install";
import { SdkLang } from "@/components/sdk/sdk-lang";
import { SdkLangBar } from "@/components/sdk/sdk-lang-bar";
import { SdkGuideLinks, SdkResourceGrid } from "@/components/sdk/sdk-overview";
import { SdkResource } from "@/components/sdk/sdk-resource";
import { SdkFieldRow, SdkFields, SdkSymbol } from "@/components/sdk/sdk-symbol";
import type { OpenAPIPageProps_Preloaded } from "@/components/docs/openapi-page";
import { OpenAPIPage as OpenAPIPageClient } from "@/components/docs/openapi-page-lazy";

type OpenAPIPagePreload = Pick<OpenAPIPageProps_Preloaded, "preloaded">;
type GeneratedOpenAPIPageProps = Omit<OpenAPIPageProps_Preloaded, "preloaded">;

function createPreloadedOpenAPIPage(
  openapiPreload: OpenAPIPagePreload | undefined,
  locale: Locale
) {
  function OpenAPIPage(props: GeneratedOpenAPIPageProps) {
    if (!openapiPreload) {
      throw new Error("OpenAPIPage rendered without preloaded OpenAPI documents.");
    }
    const page = (
      <OpenAPIPageClient
        {...withSDKCodeSamples(
          withPageDocument({ ...props, preloaded: openapiPreload.preloaded }),
          samples as SDKSampleManifest
        )}
      />
    );
    return locale === "pt-BR" ? (
      <I18nProvider locale={locale} translations={portugueseApiLabels}>
        {page}
      </I18nProvider>
    ) : (
      page
    );
  }

  return OpenAPIPage;
}

export function getMDXComponents(openapiPreload?: OpenAPIPagePreload, locale: Locale = "en") {
  const OpenAPIPage = createPreloadedOpenAPIPage(openapiPreload, locale);
  return {
    ...defaultMdxComponents,
    h2: (props: ComponentProps<typeof DocsH2>) => <DocsH2 {...props} locale={locale} />,
    h3: DocsH3,
    a: DocsLink,
    code: DocsInlineCode,
    pre: DocsPre,
    table: DocsTable,
    Callout,
    OpenAPIPage,
    APIPage: OpenAPIPage,
    ApiResourceGrid: () => <ApiResourceGrid locale={locale} />,
    CurrentReleaseTag,
    InstallCommand,
    Mermaid,
    GroupIndex,
    GroupRow: (props: ComponentProps<typeof GroupRow>) => <GroupRow {...props} locale={locale} />,
    GuideCard,
    GuideGrid,
    OperatorNote: (props: ComponentProps<typeof OperatorNote>) => (
      <OperatorNote {...props} label={props.label ?? m.docs_ui_note({}, { locale })} />
    ),
    PathCard,
    PathGrid,
    PathLink,
    RouteList,
    RouteRow,
    SdkField: SdkFieldRow,
    SdkFields,
    SdkGuideLinks: () => <SdkGuideLinks locale={locale} />,
    SdkLang,
    SdkLangBar,
    SdkResource: (props: ComponentProps<typeof SdkResource>) => (
      <SdkResource {...props} locale={locale} />
    ),
    SdkResourceGrid: () => <SdkResourceGrid locale={locale} />,
    SdkSymbol,
    Workflow,
    WorkflowStep,
  };
}
