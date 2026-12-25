import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/desktop_dialog";

import type { GuestPolicy, PartitionGrants } from "./browser-session";

/** A device that macOS also protects with its own question. */
export type MediaDevice = "microphone" | "camera";

const questions = {
  // One answer for both devices. Older releases stored no other answer for a device.
  media: m.desktop_dialog_allow_media,
  microphone: m.desktop_dialog_allow_microphone,
  camera: m.desktop_dialog_allow_camera,
  "clipboard-read": m.desktop_dialog_allow_read_clipboard,
};

export interface PagePermission {
  /** The answer that the partition stores. */
  grant: keyof typeof questions;
  devices: readonly MediaDevice[];
}

const both: readonly MediaDevice[] = ["microphone", "camera"];

/**
 * What the operator can give to a page. A page gets no location, because Electron has no service
 * that finds it.
 */
export function pagePermission(
  permission: string,
  mediaTypes: readonly string[] = []
): PagePermission | undefined {
  if (permission === "clipboard-read") return { grant: "clipboard-read", devices: [] };
  if (permission !== "media") return undefined;
  const audio = mediaTypes.includes("audio");
  const video = mediaTypes.includes("video");
  // A request that names no device can use each of them.
  if (audio === video) return { grant: "media", devices: both };
  const device = audio ? "microphone" : "camera";
  return { grant: device, devices: [device] };
}

function grantKey(origin: string, grant: string) {
  return JSON.stringify([origin, grant]);
}

export function permitsPage(
  grants: PartitionGrants,
  origin: string,
  { grant, devices }: PagePermission
): boolean {
  if (grants.permits(grantKey(origin, grant))) return true;
  if (!devices.length) return false;
  return (
    grants.permits(grantKey(origin, "media")) ||
    devices.every(device => grants.permits(grantKey(origin, device)))
  );
}

/** Stores an answer only when the system also lets the app use the devices. */
export async function requestPagePermission(
  grants: PartitionGrants,
  origin: string,
  asked: PagePermission,
  { prompt, useDevices }: Pick<GuestPolicy, "prompt" | "useDevices">
): Promise<boolean> {
  if (permitsPage(grants, origin, asked)) return useDevices(asked.devices);
  const question = questions[asked.grant]({ site: origin }, { locale: getLocale() });
  return grants.request(
    grantKey(origin, asked.grant),
    async () => (await prompt(question)) && (await useDevices(asked.devices))
  );
}
