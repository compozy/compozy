import { storyAgentNames, storyWorkspaceIds } from "@/storybook/fintech-scenario";

import type {
  InstalledNativeApp,
  NativeAppActivity,
  NativeAppGrant,
  NativeAppStatus,
  StoppedNativeAppRun,
} from "../types";

export const installedNativeAppFixtures: InstalledNativeApp[] = [
  { app_id: "com.apple.TextEdit", display_name: "TextEdit" },
  { app_id: "com.apple.iWork.Numbers", display_name: "Numbers" },
  { app_id: "com.apple.Notes", display_name: "Notes" },
  { app_id: "com.apple.Terminal", display_name: "Terminal", refusal: "terminal" },
  { app_id: "com.apple.Safari", display_name: "Safari", refusal: "browser" },
];

export const nativeAppGrantFixtures: NativeAppGrant[] = [
  {
    agent_name: storyAgentNames.cfo,
    workspace_id: storyWorkspaceIds.hq,
    app_id: "com.apple.iWork.Numbers",
    display_name: "Numbers",
    access: "control",
    created_at: 1_798_761_600,
  },
  {
    agent_name: storyAgentNames.cfo,
    workspace_id: storyWorkspaceIds.hq,
    app_id: "com.apple.Notes",
    display_name: "Notes",
    access: "read",
    created_at: 1_798_761_700,
  },
  {
    agent_name: storyAgentNames.cto,
    workspace_id: "",
    app_id: "com.apple.TextEdit",
    display_name: "TextEdit",
    access: "control",
    created_at: 1_798_761_800,
  },
];

export const nativeAppActivityFixture: NativeAppActivity = {
  agent_name: storyAgentNames.cfo,
  workspace_id: storyWorkspaceIds.hq,
  session_id: "sess-desktop-app",
  app_id: "com.apple.iWork.Numbers",
  display_name: "Numbers",
  waiting: false,
};

export const stoppedNativeAppRunFixture: StoppedNativeAppRun = {
  agent_name: storyAgentNames.cfo,
  workspace_id: storyWorkspaceIds.hq,
  session_id: "sess-desktop-app",
};

/** A Mac with each permission, while a person uses it. */
export const nativeAppStatusFixture: NativeAppStatus = {
  enabled: true,
  platform: "darwin",
  state: "operator_active",
  permissions: [
    { name: "accessibility", granted: true },
    { name: "screen_recording", granted: true },
    { name: "input_monitoring", granted: true },
  ],
  apps: installedNativeAppFixtures,
  active: null,
  stopped: [],
};
