import type { Locale } from "@compozy/i18n";
import { ImageResponse } from "next/og";
import type { CSSProperties } from "react";
import { loadOGFonts } from "../fonts";
import { LogoLockup } from "../logo";
import {
  BEAM,
  COLORS,
  FONTS,
  formatOGFooterUrl,
  GLOW,
  OG_RESPONSE_HEADERS,
  PAGE_TITLE_SIZES,
  SIZE,
  titleFontSize,
  truncate,
} from "../tokens";
import { Chip } from "./chip";

export interface RenderPageOGInput {
  locale?: Locale;
  eyebrow: string;
  title: string;
  description?: string;
  path: string;
  meta?: string;
  chips?: readonly string[];
}

const BRAND_CHIP = "COMPOZYOS";

const canvasStyle: CSSProperties = {
  width: "100%",
  height: "100%",
  display: "flex",
  flexDirection: "column",
  backgroundColor: COLORS.canvas,
  backgroundImage: GLOW,
  color: COLORS.textPrimary,
  fontFamily: FONTS.sans,
  padding: "72px",
};

const headerStyle: CSSProperties = {
  display: "flex",
  flexDirection: "row",
  alignItems: "center",
  justifyContent: "space-between",
  paddingBottom: "28px",
  borderBottom: `1px solid ${COLORS.hairline}`,
  gap: "24px",
};

const metaStyle: CSSProperties = {
  display: "flex",
  flexDirection: "row",
  alignItems: "center",
  gap: "18px",
  fontFamily: FONTS.mono,
  fontSize: "18px",
  letterSpacing: "0.06em",
  fontWeight: 500,
};

const beamStyle: CSSProperties = {
  width: "48px",
  height: "2px",
  borderRadius: "2px",
  backgroundImage: BEAM,
};

const eyebrowTextStyle: CSSProperties = {
  color: COLORS.brandText,
  textTransform: "uppercase",
};

const metaGroupStyle: CSSProperties = {
  display: "flex",
  alignItems: "center",
  gap: "18px",
};

const metaDividerStyle: CSSProperties = {
  width: "1px",
  height: "16px",
  backgroundColor: COLORS.hairline,
};

const metaTextStyle: CSSProperties = {
  color: COLORS.textSecondary,
  textTransform: "uppercase",
};

const bodyStyle: CSSProperties = {
  display: "flex",
  flexDirection: "column",
  justifyContent: "center",
  flexGrow: 1,
  gap: "24px",
  paddingTop: "32px",
  paddingBottom: "32px",
};

const titleStyle: CSSProperties = {
  fontFamily: FONTS.display,
  lineHeight: 1.02,
  letterSpacing: "-0.03em",
  color: COLORS.textPrimary,
  fontWeight: 400,
  maxWidth: "1000px",
};

const descriptionStyle: CSSProperties = {
  fontFamily: FONTS.sans,
  fontSize: "24px",
  lineHeight: 1.45,
  color: COLORS.textSecondary,
  maxWidth: "960px",
  fontWeight: 400,
};

const footerStyle: CSSProperties = {
  display: "flex",
  flexDirection: "row",
  alignItems: "center",
  justifyContent: "space-between",
  borderTop: `1px solid ${COLORS.hairline}`,
  paddingTop: "24px",
  gap: "24px",
};

const urlStyle: CSSProperties = {
  display: "flex",
  fontFamily: FONTS.mono,
  fontSize: "18px",
  color: COLORS.textSecondary,
  fontWeight: 500,
  letterSpacing: "0.04em",
};

const chipsStyle: CSSProperties = {
  display: "flex",
  flexDirection: "row",
  gap: "12px",
  alignItems: "center",
};

function selectChips(chips: readonly string[]): string[] {
  const seen = new Set<string>();
  const out: string[] = [];
  for (const raw of chips) {
    const label = truncate(raw.trim(), 24);
    if (!label || seen.has(label)) continue;
    seen.add(label);
    out.push(label);
    if (out.length === 2) break;
  }
  return out;
}

export async function renderPageOG({
  locale = "en",
  eyebrow,
  title,
  description,
  path,
  meta,
  chips = [],
}: RenderPageOGInput): Promise<ImageResponse> {
  const fonts = await loadOGFonts();
  const safeEyebrow = truncate(eyebrow, 32);
  const safeMeta = truncate(meta, 24);
  const safeTitle = truncate(title, 120);
  const safeDescription = truncate(description, 165);
  const headingFontSize = titleFontSize(safeTitle, PAGE_TITLE_SIZES);
  const footerUrl = formatOGFooterUrl(path, locale, 52);
  const visibleChips = selectChips(chips);

  return new ImageResponse(
    <div style={canvasStyle}>
      <div style={headerStyle}>
        <LogoLockup height={44} letteringFill={COLORS.textPrimary} />
        <div style={metaStyle}>
          <span style={beamStyle} />
          <span style={eyebrowTextStyle}>{safeEyebrow}</span>
          {safeMeta ? (
            <div style={metaGroupStyle}>
              <span style={metaDividerStyle} />
              <span style={metaTextStyle}>{safeMeta}</span>
            </div>
          ) : null}
        </div>
      </div>

      <div style={bodyStyle}>
        <div style={{ ...titleStyle, fontSize: headingFontSize }}>{safeTitle}</div>
        {safeDescription ? <div style={descriptionStyle}>{safeDescription}</div> : null}
      </div>

      <div style={footerStyle}>
        <div style={urlStyle}>{footerUrl}</div>
        <div style={chipsStyle}>
          {visibleChips.map(label => (
            <Chip key={label}>{label}</Chip>
          ))}
          <Chip brand>{BRAND_CHIP}</Chip>
        </div>
      </div>
    </div>,
    {
      ...SIZE,
      headers: OG_RESPONSE_HEADERS,
      fonts: fonts.map(font => ({
        name: font.name,
        data: font.data,
        weight: font.weight,
        style: font.style,
      })),
    }
  );
}
