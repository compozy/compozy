import type { CodeBlockResolvedTheme } from "./code-theme";
import { MERMAID_LABEL_MARKUP, mermaidLoadsExternalResources } from "./mermaid-external-resources";
import type { MermaidImage } from "./mermaid-image-cache";

type Mermaid = typeof import("mermaid").default;

/** Mermaid's own limits, stated here because the check below parses the source before Mermaid does. */
const MAX_DIAGRAM_CHARS = 50_000;
const MAX_DIAGRAM_EDGES = 500;
/** One diagram that never finishes must not hold the diagrams behind it. */
const RENDER_TIME_LIMIT_MS = 10_000;

// Mermaid owns mutable global configuration. Serialize configuration and rendering together so
// simultaneous diagrams cannot borrow another diagram's theme or security configuration.
let pending: Promise<unknown> = Promise.resolve();
const inFlight = new Map<string, Promise<MermaidImage>>();

function configureMermaid(mermaid: Mermaid, theme: CodeBlockResolvedTheme): void {
  mermaid.initialize({
    startOnLoad: false,
    securityLevel: "strict",
    htmlLabels: false,
    flowchart: { htmlLabels: false },
    theme: theme === "dark" ? "dark" : "default",
    maxTextSize: MAX_DIAGRAM_CHARS,
    maxEdges: MAX_DIAGRAM_EDGES,
    dompurifyConfig: MERMAID_LABEL_MARKUP,
    suppressErrorRendering: true,
    // Source directives/frontmatter must not relax the renderer's security policy. The style keys
    // take free CSS text, which can load an external resource.
    secure: [
      "securityLevel",
      "theme",
      "themeVariables",
      "themeCSS",
      "fontFamily",
      "altFontFamily",
      "dompurifyConfig",
      "startOnLoad",
      "htmlLabels",
      "flowchart",
      "secure",
      "maxTextSize",
      "maxEdges",
      "suppressErrorRendering",
    ],
  });
}

function svgImage(svg: string): string {
  const svgDocument = new DOMParser().parseFromString(svg, "image/svg+xml");
  const root = svgDocument.documentElement;
  const viewBox = root
    .getAttribute("viewBox")
    ?.trim()
    .split(/[\s,]+/)
    .map(Number);
  // Mermaid uses percentage widths. Give image documents intrinsic dimensions so CSS
  // can shrink a diagram without stretching a small diagram to fill the transcript.
  if (
    viewBox?.length === 4 &&
    viewBox.every(Number.isFinite) &&
    viewBox[2]! > 0 &&
    viewBox[3]! > 0
  ) {
    root.setAttribute("width", String(viewBox[2]));
    root.setAttribute("height", String(viewBox[3]));
  }
  // SVG image documents disable scripts, interaction, and external resource loading. Never
  // insert generated SVG as Markdown HTML or relax the Markdown element allowlist.
  return `data:image/svg+xml;charset=utf-8,${encodeURIComponent(new XMLSerializer().serializeToString(root))}`;
}

async function drawDiagram(
  mermaid: Mermaid,
  code: string,
  theme: CodeBlockResolvedTheme,
  container: HTMLElement
): Promise<MermaidImage> {
  // `mermaid.render` has its own queue, which a diagram that never finishes would block for good.
  const { mermaidAPI } = mermaid;
  configureMermaid(mermaid, theme);
  const { config } = await mermaidAPI.parse(code);
  // react-doctor-disable-next-line react-doctor/server-sequential-independent-await -- Mermaid keeps one configuration for the page, and both calls change it
  const diagram = await mermaidAPI.getDiagramFromText(code);
  // Mermaid measures the diagram in the live page, where each address that it uses is a request.
  if (mermaidLoadsExternalResources(diagram, config)) return null;
  const { svg } = await mermaidAPI.render(`mermaid-${crypto.randomUUID()}`, code, container);
  return svgImage(svg);
}

async function renderDiagram(code: string, theme: CodeBlockResolvedTheme): Promise<MermaidImage> {
  const { default: mermaid } = await import("mermaid");
  const container = document.createElement("div");
  container.style.position = "absolute";
  container.style.visibility = "hidden";
  document.body.append(container);
  let timer: ReturnType<typeof setTimeout> | undefined;
  const timeLimit = new Promise<never>((_resolve, reject) => {
    timer = setTimeout(
      () => reject(new Error("Mermaid took too long to draw a diagram")),
      RENDER_TIME_LIMIT_MS
    );
  });
  const drawing = drawDiagram(mermaid, code, theme, container).catch((error: unknown) => {
    // The browser reports a renderer chunk that did not load as a TypeError. It can load later.
    if (error instanceof TypeError) throw error;
    return null;
  });
  try {
    return await Promise.race([drawing, timeLimit]);
  } finally {
    clearTimeout(timer);
    container.remove();
  }
}

/**
 * Serializes strict, theme-aware rendering into an isolated SVG image with intrinsic dimensions.
 * Resolves to `null` for a source that stays source: invalid, too large, or one that needs an
 * external resource. Rejects when the renderer cannot load or takes too long, so the caller can try
 * again later.
 */
export function renderMermaidImage(
  code: string,
  theme: CodeBlockResolvedTheme
): Promise<MermaidImage> {
  if (code.length > MAX_DIAGRAM_CHARS) return Promise.resolve(null);
  const key = `${theme}:${code}`;
  const running = inFlight.get(key);
  if (running) return running;
  const result = pending.then(() => renderDiagram(code, theme));
  const settle = () => {
    inFlight.delete(key);
  };
  inFlight.set(key, result);
  pending = result.then(settle, settle);
  return result;
}
