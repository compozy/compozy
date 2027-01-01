import * as Crypto from "expo-crypto";
import * as Device from "expo-device";
import { File } from "expo-file-system";
import { AppState, Linking, Platform } from "react-native";

import {
  CompozyBridge,
  bridgeDataUriFetch,
  bridgeFetch,
  cloudFetch,
  connectComputer,
  encodeMultipart,
  openBridgeStream,
  resumeBridge,
  suspendBridge,
} from "compozy-bridge";

import { createComputerCalls } from "@/data/computer-calls";
import { createComputerSessionsApi } from "@/data/computer-sessions";
import type { CompozyDataSource } from "@/data/data-source";
import { expoBiometrics } from "@/data/expo-biometrics";
import { createMemoryStore, type KeyValueStore } from "@/data/key-value-store";
import { createReminderSettings } from "@/data/reminder-settings";
import { forgetAgentFaces } from "@/features/agents/agent-faces-store";
import { findInterruptedPick } from "@/features/sessions/composer/interrupted-pick";
import { forgetOutboxes } from "@/features/sessions/session-outbox";

import { createCloudAccount } from "./account/cloud-account";
import { createCloudAuth } from "./auth/cloud-auth";
import { ProviderSignIn } from "./auth/provider-sign-in";
import { AUTH_REDIRECT_URI, createRedirectWaiter } from "./auth/redirect";
import { createCloudBilling } from "./billing/cloud-billing";
import { createRevenueCatStore } from "./billing/revenuecat-store";
import { ComputersService } from "./computers/computers-service";
import { createComputerCredentialsApi } from "./credentials/computer-credentials";
import { createE2EClock } from "./e2e-clock";
import { createE2EPush } from "./e2e-push";
import { deleteImageFiles } from "./image-files";
import { computerHeldActions } from "./needs-you/held-actions";
import { createComputerNeedsYouApi } from "./needs-you/computer-needs-you";
import { createNativeNotifications } from "./notifications/native-notifications";
import { openPreferences } from "./preferences-storage";
import { deleteSecureStorage, openSecureStorage } from "./secure-storage";
import { createSessionCache } from "./session-cache";

/** Delay before the app reads locked credentials again while it is already in the foreground. */
const UNLOCK_RETRY_MS = 1_000;

/** Public SDK keys. Expo writes each value into the bundle, so each name must be complete here. */
const REVENUECAT_KEY = Platform.select({
  ios: process.env.EXPO_PUBLIC_COMPOZY_REVENUECAT_IOS_KEY,
  android: process.env.EXPO_PUBLIC_COMPOZY_REVENUECAT_ANDROID_KEY,
});

/** Delegates to the current store. The encrypted store replaces it when its key is readable. */
function createStoreHandle() {
  let current: KeyValueStore = createMemoryStore();
  const store: KeyValueStore = {
    getString: key => current.getString(key),
    getNumber: key => current.getNumber(key),
    getBoolean: key => current.getBoolean(key),
    set: (key, value) => current.set(key, value),
    remove: key => {
      current.remove(key);
    },
  };
  const open = () =>
    openSecureStorage().then(
      opened => {
        current = opened;
      },
      // Without its key the app keeps values in memory only. App lock then uses its default: on.
      () => undefined
    );
  const reset = () => {
    // The open store stays in use, so a value written before it takes the new key is not lost.
    current = deleteSecureStorage() ?? createMemoryStore();
    void open();
  };
  return { store, open, reset };
}

function deviceInfo() {
  const model = Device.modelName ?? (Platform.OS === "ios" ? "iPhone" : "Android phone");
  return { name: model, model };
}

function nextForeground(): Promise<void> {
  return new Promise(resolve => {
    if (AppState.currentState === "active") {
      setTimeout(resolve, UNLOCK_RETRY_MS);
      return;
    }
    const subscription = AppState.addEventListener("change", state => {
      if (state !== "active") return;
      subscription.remove();
      resolve();
    });
  });
}

/**
 * Composition root of the app over `compozy-bridge`. Only `data/app-data-source.ts` loads it,
 * because the native module does not exist in Expo Go. It lives as long as the app does.
 */
export function createNativeDataSource(): CompozyDataSource {
  const { store, open, reset } = createStoreHandle();
  let cleaned = false;
  // The first read of the session opens the store, before a screen can add a photo.
  const openStore = async () => {
    await open();
    if (cleaned) return;
    cleaned = true;
    const keepPicked = findInterruptedPick(store);
    void deleteImageFiles(nextForeground, { keepPicked }).catch(() => undefined);
  };
  const clock = createE2EClock();
  const computers = new ComputersService({ cloudFetch, connectComputer });
  const notifications = createNativeNotifications({ cloudFetch, store });

  const sessions = createComputerSessionsApi(
    {
      fetchFor: bridgeFetch,
      reportFailure: computers.reportFailure,
      canWatchAllProfiles: computers.canWatchAllProfiles,
      dataUriFetchFor: bridgeDataUriFetch,
      openStream: openBridgeStream,
      encodeMultipart,
      readFile: uri => new File(uri).bytes(),
    },
    createSessionCache(store)
  );

  const provider = new ProviderSignIn({
    native: CompozyBridge,
    platform: Platform.OS === "ios" ? "ios" : "android",
    device: deviceInfo,
    waitForRedirect: createRedirectWaiter({
      redirectUri: AUTH_REDIRECT_URI,
      addUrlListener: listener => Linking.addEventListener("url", ({ url }) => listener(url)),
      addAppStateListener: listener => AppState.addEventListener("change", listener),
    }),
  });
  const auth = createCloudAuth({
    provider,
    getSession: () => CompozyBridge.getSession(),
    signOut: () => {
      notifications.reset();
      return CompozyBridge.signOut();
    },
    onSessionChange: listener => {
      CompozyBridge.addListener("sessionChange", listener);
    },
    cloudFetch,
    store,
    openStore,
    nextForeground,
    deleteLocalData: () => {
      computers.reset();
      notifications.reset();
      forgetOutboxes(sessions);
      forgetAgentFaces(sessions);
      sessions.reset();
      reset();
    },
  });

  const account = createCloudAccount({
    cloudFetch,
    provider,
    deleteLocalAccount: () => auth.signOut(),
  });

  const calls = createComputerCalls(bridgeFetch, computers.reportFailure);
  const needsYou = createComputerNeedsYouApi({
    held: computerHeldActions(calls),
    canAnswerSet: computers.canAnswerSet,
    computers,
    sessions,
    calls,
    account,
  });
  const credentials = createComputerCredentialsApi({
    computers,
    sessions,
    calls,
    bridge: CompozyBridge,
    store,
    // Without the copy, the types do not accept a view of a shared buffer.
    sha256: async bytes =>
      new Uint8Array(
        await Crypto.digest(Crypto.CryptoDigestAlgorithm.SHA256, new Uint8Array(bytes))
      ),
    randomBytes: Crypto.getRandomBytes,
    deviceName: () => deviceInfo().name,
  });
  const e2ePush = createE2EPush({
    needsYou,
    pushPublicKey: () => CompozyBridge.pushPublicKey(),
    generatePushKey: () => CompozyBridge.generatePushKey(),
  });

  // The native client outlives a JavaScript runtime, so an earlier one can have left it suspended.
  if (AppState.currentState !== "background") resumeBridge();

  // These listeners come before those of the screens. So the clock moves before the app lock reads
  // it, and the tunnels are open again before the first poll.
  Linking.addEventListener("url", ({ url }) => {
    if (!clock.handleLink(url)) e2ePush.handleLink(url);
  });
  AppState.addEventListener("change", state => {
    clock.handleAppState(state);
    if (state === "background") suspendBridge();
    if (state === "active") {
      resumeBridge();
      notifications.handleForeground();
    }
  });

  return {
    auth,
    account,
    billing: createCloudBilling(cloudFetch),
    store: createRevenueCatStore({
      apiKey: REVENUECAT_KEY,
      load: () => import("react-native-purchases"),
    }),
    appLock: {
      store,
      now: clock.now,
      setSecureRecents: enabled => CompozyBridge.setSecureRecents(enabled),
    },
    computers,
    needsYou,
    credentials,
    sessions,
    biometrics: expoBiometrics,
    notifications: notifications.api,
    reminders: createReminderSettings(calls, store),
    preferences: openPreferences(),
    storage: store,
  };
}
