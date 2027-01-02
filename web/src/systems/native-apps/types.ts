import type { components } from "@compozy/client";

type Schemas = components["schemas"];

export type NativeAppStatus = Schemas["NativeAppStatus"];
export type NativeAppActivity = Schemas["NativeAppActivity"];
export type NativeAppGrant = Schemas["NativeAppGrant"];
export type InstalledNativeApp = Schemas["NativeAppApp"];
export type NativeAppAccess = "read" | "control";

/** One agent in one project. A permission belongs to this pair and to one profile. */
export interface NativeAppHolder {
  agentName: string;
  /** Empty for the User scope. */
  workspaceId: string;
}

/** A session that Stop blocks until its next message. */
export type StoppedNativeAppRun = Schemas["NativeAppStoppedRun"];
