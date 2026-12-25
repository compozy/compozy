import * as ImagePicker from "expo-image-picker";

import type { PickedImage } from "./prepare-image";

export type PickResult =
  | { kind: "picked"; images: PickedImage[] }
  | { kind: "cancelled" }
  /** The user denied the camera. Only the system settings can change it. */
  | { kind: "camera_denied" };

function toResult(result: ImagePicker.ImagePickerResult): PickResult {
  if (result.canceled) return { kind: "cancelled" };
  return {
    kind: "picked",
    images: result.assets.map(({ uri, width, height }) => ({ uri, width, height })),
  };
}

/** The photos of a picker that was open when Android ended the app. Android gives them once. */
export async function picksBeforeRestart(): Promise<PickedImage[]> {
  const result = await ImagePicker.getPendingResultAsync();
  if (!result || "code" in result) return [];
  const picked = toResult(result);
  return picked.kind === "picked" ? picked.images : [];
}

/** Opens the system photo picker. The app sees only the photos that the user picks. */
export async function pickFromLibrary(limit: number): Promise<PickResult> {
  return toResult(
    await ImagePicker.launchImageLibraryAsync({
      mediaTypes: ["images"],
      allowsMultipleSelection: limit > 1,
      selectionLimit: limit,
      exif: false,
    })
  );
}

/** Asks for the camera at the first use, then opens it. */
export async function takePhoto(): Promise<PickResult> {
  const permission = await ImagePicker.requestCameraPermissionsAsync();
  if (!permission.granted) return { kind: "camera_denied" };
  return toResult(await ImagePicker.launchCameraAsync({ mediaTypes: ["images"], exif: false }));
}
