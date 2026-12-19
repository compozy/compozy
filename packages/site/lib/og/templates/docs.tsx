import type { Locale } from "@compozy/i18n";
import { ImageResponse } from "next/og";
import type { CSSProperties } from "react";
import { loadOGFonts } from "../fonts";
import { LogoLockup } from "../logo";
import { BEAM, COLORS, FONTS, SIZE, truncate, GLOW } from "../tokens";
import { Chip } from "./chip";

export type DocsOGVariant = "docs";

export interface RenderDocsOGInput {
  locale?: Locale;
  variant: DocsOGVariant;
  title: string;
  description?: string;
  path: string;
}

const VARIANT_LABELS: Record<DocsOGVariant, { eyebrow: string; chip: string }> = {
  docs: { eyebrow: "COMPOZYOS DOCS", chip: "COMPOZYOS" },
};

const canvasStyle: CSSProperties = {
  width: "100%",
  height: "100%",
  display: "flex",
  flexDirection: "column",
  backgroundColor: COLORS.canvas,
  backgroundImage: GLOW,
  color: COLORS.textPrimary,
  fontFamily: FONTS.sans,
  padding: "80px",
};

const metaStyle: CSSProperties = {
  display: "flex",
  flexDirection: "row",
  alignItems: "center",
  gap: "20px",
  fontFamily: FONTS.mono,
  fontSize: "20px",
  letterSpacing: "0.06em",
  fontWeight: 500,
};

const titleStyle: CSSProperties = {
  fontFamily: FONTS.display,
  fontSize: "72px",
  lineHeight: 1.0,
  letterSpacing: "-0.03em",
  color: COLORS.textPrimary,
  fontWeight: 400,
  maxWidth: "1000px",
};

export async function renderDocsOG({
  locale = "en",
  variant,
  title,
  description,
  path,
}: RenderDocsOGInput): Promise<ImageResponse> {
  const fonts = await loadOGFonts();
  const labels = VARIANT_LABELS[variant];
  const safeTitle = truncate(title, 120);
  const safeDescription = truncate(description, 165);

  return new ImageResponse(
    <div style={canvasStyle}>
      <div
        style={{
          display: "flex",
          flexDirection: "row",
          alignItems: "center",
          paddingBottom: "32px",
          borderBottom: `1px solid ${COLORS.hairline}`,
          gap: "24px",
        }}
      >
        <LogoLockup height={42} letteringFill={COLORS.textPrimary} />
        <div style={metaStyle}>
          <span style={{ color: COLORS.brandText, textTransform: "uppercase" }}>
            {locale === "en" ? labels.eyebrow : "DOCUMENTAÇÃO DO COMPOZYOS"}
          </span>
          <span
            style={{ width: "48px", height: "2px", borderRadius: "2px", backgroundImage: BEAM }}
          />
          <span style={{ color: COLORS.textTertiary }}>{path}</span>
        </div>
      </div>

      <div
        style={{
          display: "flex",
          flexDirection: "column",
          justifyContent: "center",
          flexGrow: 1,
          gap: "28px",
          paddingTop: "40px",
          paddingBottom: "40px",
        }}
      >
        <div style={titleStyle}>{safeTitle}</div>
        {safeDescription ? (
          <div
            style={{
              fontFamily: FONTS.sans,
              fontSize: "24px",
              lineHeight: 1.4,
              color: COLORS.textSecondary,
              maxWidth: "1000px",
              fontWeight: 400,
            }}
          >
            {safeDescription}
          </div>
        ) : null}
      </div>

      <div
        style={{
          display: "flex",
          flexDirection: "row",
          alignItems: "center",
          justifyContent: "space-between",
          borderTop: `1px solid ${COLORS.hairline}`,
          paddingTop: "28px",
        }}
      >
        <div
          style={{
            display: "flex",
            fontFamily: FONTS.mono,
            fontSize: "20px",
            color: COLORS.textSecondary,
            fontWeight: 500,
            letterSpacing: "0.04em",
          }}
        >
          compozy.com
        </div>
        <div
          style={{
            display: "flex",
            flexDirection: "row",
            gap: "12px",
            alignItems: "center",
          }}
        >
          <Chip>{locale === "en" ? "DOCS" : "DOCUMENTAÇÃO"}</Chip>
          <Chip brand>{labels.chip}</Chip>
        </div>
      </div>
    </div>,
    {
      ...SIZE,
      fonts: fonts.map(font => ({
        name: font.name,
        data: font.data,
        weight: font.weight,
        style: font.style,
      })),
    }
  );
}
