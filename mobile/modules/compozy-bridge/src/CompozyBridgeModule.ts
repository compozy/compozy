import { NativeModule, requireNativeModule } from "expo";

import type { CompozyBridgeEvents, CompozyBridgeNative } from "./CompozyBridge.types";

declare class CompozyBridgeModule
  extends NativeModule<CompozyBridgeEvents>
  implements CompozyBridgeNative
{
  getSession: CompozyBridgeNative["getSession"];
  beginAuthorize: CompozyBridgeNative["beginAuthorize"];
  openAuthSession: CompozyBridgeNative["openAuthSession"];
  completeAuthorize: CompozyBridgeNative["completeAuthorize"];
  cancelAuthorize: CompozyBridgeNative["cancelAuthorize"];
  signInWithApple: CompozyBridgeNative["signInWithApple"];
  submitReauthEmailCode: CompozyBridgeNative["submitReauthEmailCode"];
  cloudFetch: CompozyBridgeNative["cloudFetch"];
  connectComputer: CompozyBridgeNative["connectComputer"];
  bridgeRequest: CompozyBridgeNative["bridgeRequest"];
  openStream: CompozyBridgeNative["openStream"];
  closeStream: CompozyBridgeNative["closeStream"];
  suspend: CompozyBridgeNative["suspend"];
  resume: CompozyBridgeNative["resume"];
  generatePushKey: CompozyBridgeNative["generatePushKey"];
  pushPublicKey: CompozyBridgeNative["pushPublicKey"];
  signPushAttestation: CompozyBridgeNative["signPushAttestation"];
  deletePushKey: CompozyBridgeNative["deletePushKey"];
  createApprovalKey: CompozyBridgeNative["createApprovalKey"];
  approvalKeyState: CompozyBridgeNative["approvalKeyState"];
  signWithApprovalKey: CompozyBridgeNative["signWithApprovalKey"];
  deleteApprovalKey: CompozyBridgeNative["deleteApprovalKey"];
  setVisibleSession: CompozyBridgeNative["setVisibleSession"];
  deliveredNotifications: CompozyBridgeNative["deliveredNotifications"];
  dismissNotifications: CompozyBridgeNative["dismissNotifications"];
  setLocale: CompozyBridgeNative["setLocale"];
  signOut: CompozyBridgeNative["signOut"];
  storageKey: CompozyBridgeNative["storageKey"];
  setSecureRecents: CompozyBridgeNative["setSecureRecents"];
}

export default requireNativeModule<CompozyBridgeModule>("CompozyBridge");
