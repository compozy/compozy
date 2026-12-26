import type { OperationQuery, OperationRequestBody, OperationResponse } from "@/lib/api-contract";
import type { ComputerId } from "@/lib/computer-scope";

export interface BrowserScope extends BrowserProfileScope {
  workspaceId: string;
}
export interface BrowserProfileScope {
  computerId?: ComputerId;
  profile?: string;
}
export type BrowserStatus = OperationResponse<"browserStatus", 200>;
export type BrowserInstalling = OperationResponse<"browserOpen", 202>;
export type BrowserFindResult = OperationResponse<"browserFind", 200>;
export type BrowserHighlight = NonNullable<BrowserFindResult["highlight"]>;
export type BrowserTab = OperationResponse<"browserGet", 200>;
export type BrowserTabPage = OperationResponse<"browserList", 200>;
/** Where a list or an event stands in the catalog. `seq` compares only within one `epoch`. */
export type BrowserCatalogPosition = BrowserTabPage["catalog"];
export type BrowserAgentRef = NonNullable<BrowserTab["use"]["acting"]>[number];
/** The session whose Browser holds a tab; empty for the workspace Browser. */
export type BrowserHomeId = string;
export type BrowserViewport = BrowserTab["viewport"];
export type BrowserControl = BrowserTab["control"];
export type BrowserProfile = OperationResponse<"browserProfileCreateForProfile", 200>;
export type BrowserVaultPolicy = OperationResponse<"browserVaultPutForProfile", 200>;
export type BrowserLoginRequest = OperationResponse<"browserLoginGet", 200>;
export type BrowserJournalEntry = OperationResponse<"browserJournalList", 200>["entries"][number];
export type BrowserJournalFacets = OperationResponse<"browserJournalFacets", 200>;
export type BrowserFacetFilters = Omit<
  NonNullable<OperationQuery<"browserJournalFacets">>,
  "profile"
>;
export type BrowserRecentVisit = OperationResponse<
  "browserRecentVisitsForProfile",
  200
>["visits"][number];
export type BrowserDownload = OperationResponse<"browserDownloads", 200>["downloads"][number];
export type BrowserThumbnailWidth = 320 | 480;
export type BrowserCloseReason = NonNullable<OperationResponse<"browserGet", 404>["reason"]>;
export type BrowserCertificate = NonNullable<NonNullable<BrowserTab["load_error"]>["certificate"]>;
export type BrowserDialogAnswer = NonNullable<OperationRequestBody<"browserAct">["dialog"]> & {
  username?: string;
  password?: string;
};
export type BrowserLog = OperationResponse<"browserLogs", 200>["entries"][number];
export type BrowserJournalFilters = Omit<
  NonNullable<OperationQuery<"browserJournalList">>,
  "profile" | "cursor"
>;
export type BrowserLogFilters = Omit<NonNullable<OperationQuery<"browserLogs">>, "profile">;
export type BrowserTabFilters = Omit<NonNullable<OperationQuery<"browserList">>, "profile">;
export type BrowserOpenRequest = OperationRequestBody<"browserOpen">;
export type BrowserNavigateRequest = OperationRequestBody<"browserNavigate">;
export type BrowserAnnotation = OperationResponse<"browserAnnotationCommit", 200>;
export type BrowserAnnotationSession = OperationResponse<"browserAnnotationStart", 200>;
export type BrowserSelection = OperationResponse<"browserPick", 200>;
export type BrowserElement = NonNullable<BrowserSelection["element"]>;
export type BrowserLoginImportStatus = OperationResponse<"browserLoginImportStatus", 200>;
export type BrowserLoginImportRequest = OperationRequestBody<"browserLoginImportStart">;
export type BrowserLoginImportChange = OperationRequestBody<"browserLoginImportUpdate">;
export type BrowserLoginOperation = OperationResponse<"browserLoginImportOperation", 200>;
export type BrowserLoginRemoval = OperationResponse<"browserLoginImportRemove", 200>;
/** One of the two cookie jars of a browser profile. */
export type BrowserLoginDestination = BrowserLoginRemoval["failed_destinations"][number];
/** A profile of Chrome, not of CompozyOS. */
export type BrowserLoginSource = OperationResponse<
  "browserLoginImportSourceProfiles",
  200
>["source_profiles"][number];
export type BrowserLoginSite = OperationResponse<"browserLoginImportSites", 200>["sites"][number];
export interface PendingBrowserAnnotation extends BrowserScope {
  targetSessionId: string;
  annotation: BrowserAnnotation;
}
export interface BrowserSessionTarget {
  id: string;
  title: string;
}
export interface BrowserWindowAppProps extends BrowserScope {
  projectNames?: Record<string, string>;
  loadingScope?: boolean;
  /** The session whose Browser this window shows; empty for the workspace Browser. */
  home?: BrowserHomeId;
  /** The window's name on the shell's tab strip. Without it, the app's name. */
  windowTitle?: string;
  mode: "start" | "tab" | "journal";
  tabId?: string;
  readOnly?: boolean;
  onOpenTab: (tabId: string, owner?: string) => void;
  /** Shows a pop-up in place of its opener. Without it, `onOpenTab` shows the pop-up. */
  onOpenPopup?: (tabId: string, openerId: string) => void;
  onOpenJournal: () => void;
  onOpenSettings: () => void;
  onOpenSession: (sessionId: string, owner?: string) => void;
  onOpenVault: () => void;
  sessions?: readonly BrowserSessionTarget[];
  targetSessionId?: string;
  onStartSession?: () => Promise<string>;
  onSendAnnotation?: (item: PendingBrowserAnnotation) => Promise<void> | void;
  /** Puts an image of the page in a draft. Undefined when no composer can receive it. */
  addScreenshot?: (tab: BrowserTab) => (() => void) | undefined;
  /** Puts selected text of the page in a draft. Undefined when no composer can receive it. */
  addSelection?: (tab: BrowserTab) => ((text: string) => void) | undefined;
  onOpenStart?: () => void;
  initialUrl?: string;
  searchUrl?: string;
  defaultRuntime?: string;
  defaultViewport?: BrowserViewport;
  defaultZoom?: number;
  defaultAppearance?: string;
}
