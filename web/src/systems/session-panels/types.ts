// Wire types for the experimental session panel surface (`_dx.md` "HTTP / UDS API" and
// "Block catalog (v1)"). Aliases of the generated OpenAPI schemas; the block schema of S14 is
// the source of truth for every renderer and fixture.

import type { components } from "@compozy/client";

type Schemas = components["schemas"];

export type PanelTree = Schemas["Panel"];
export type PanelBlock = Schemas["PanelBlock"];
export type PanelTab = Schemas["PanelTab"];
export type PanelPart = Schemas["PanelPart"];
export type PanelCause = Schemas["PanelCause"];
export type PanelReceipt = Schemas["PanelReceipt"];
export type PanelRowGroup = Schemas["PanelRowGroup"];
export type PanelAction = Schemas["PanelAction"];
export type PanelField = Schemas["PanelField"];
export type PanelMetric = Schemas["PanelMetric"];
export type PanelSegment = Schemas["PanelSegment"];
export type PanelSpan = Schemas["PanelSpan"];
export type PanelItem = Schemas["PanelItem"];
export type PanelRow = Schemas["PanelRow"];
export type PanelNode = Schemas["PanelNode"];
export type PanelLink = Schemas["PanelLink"];
export type PanelFileEdit = Schemas["PanelFileEdit"];
export type PanelFileEdits = Schemas["PanelFileEdits"];
export type PanelEdge = Schemas["PanelEdge"];
export type PanelMark = Schemas["PanelMark"];
export type PanelMedia = Schemas["PanelMedia"];
export type PanelMediaSeries = Schemas["PanelMediaSeries"];
export type PanelConfirmation = Schemas["PanelConfirmation"];
export type PanelDescriptor = Schemas["PanelDescriptor"];
export type PanelBadge = Schemas["PanelBadge"];
export type PanelListResponse = Schemas["PanelListResponse"];
export type PanelOpenRequest = Schemas["PanelOpenRequest"];
export type PanelOpenResponse = Schemas["PanelOpenResponse"];
export type PanelHostCapabilities = Schemas["PanelHostCapabilities"];
export type PanelActionRequest = Schemas["PanelActionRequest"];
export type PanelActionResponse = Schemas["PanelActionResponse"];
export type PanelErrorPayload = Schemas["PanelError"];
export type PanelViewFrame = Schemas["ViewFrame"];
export type PanelViewCollection = Schemas["ViewCollection"];

/** The panel protocol major version this host speaks (`internal/sessionpanel` ProtocolVersion). */
export const PANEL_PROTOCOL_VERSION = 1;

/** The transport capabilities the panel host always declares on open (ADR-006 decision 3). */
export const PANEL_HOST_CAPABILITIES = ["resync", "collection"] as const;

/** The badge tone that marks "something waits for the operator" on the head toggle. */
export const PANEL_ATTENTION_TONE = "attention";
