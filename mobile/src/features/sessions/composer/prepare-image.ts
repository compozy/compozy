import { File } from "expo-file-system";
import { ImageManipulator, SaveFormat } from "expo-image-manipulator";

import type { PreparedImage } from "@/data/sessions";

/** A picked photo, before the app changes it. */
export interface PickedImage {
  uri: string;
  width: number;
  height: number;
}

/** Long edge of an uploaded image. Agents read text in a screenshot well at this size. */
const MAX_EDGE = 2_048;
const JPEG_QUALITY = 0.85;

const SOI = 0xd8;
const SOS = 0xda;
const APP1 = 0xe1;
const APP13 = 0xed;

/**
 * Removes the metadata segments of a JPEG: EXIF and XMP (APP1), and IPTC (APP13). The re-encode
 * already drops the metadata of the camera, but a system encoder can write its own EXIF block.
 */
export function stripJpegMetadata(bytes: Uint8Array): Uint8Array {
  if (bytes[0] !== 0xff || bytes[1] !== SOI) return bytes;
  const kept: Uint8Array[] = [bytes.subarray(0, 2)];
  let offset = 2;
  while (offset + 4 <= bytes.length && bytes[offset] === 0xff) {
    const marker = bytes[offset + 1]!;
    // The image data starts here, and it has no segments to read.
    if (marker === SOS) break;
    const end = offset + 2 + ((bytes[offset + 2]! << 8) | bytes[offset + 3]!);
    if (marker !== APP1 && marker !== APP13) kept.push(bytes.subarray(offset, end));
    offset = end;
  }
  kept.push(bytes.subarray(offset));

  const out = new Uint8Array(kept.reduce((size, part) => size + part.length, 0));
  let position = 0;
  for (const part of kept) {
    out.set(part, position);
    position += part.length;
  }
  return out;
}

/** Encodes a picked photo as a new JPEG without metadata, in the app's temporary directory. */
export async function prepareImage(picked: PickedImage): Promise<PreparedImage> {
  const context = ImageManipulator.manipulate(picked.uri);
  if (Math.max(picked.width, picked.height) > MAX_EDGE) {
    context.resize(picked.width >= picked.height ? { width: MAX_EDGE } : { height: MAX_EDGE });
  }
  const rendered = await context.renderAsync();
  const saved = await rendered.saveAsync({ format: SaveFormat.JPEG, compress: JPEG_QUALITY });
  const file = new File(saved.uri);
  const bytes = stripJpegMetadata(await file.bytes());
  await file.write(bytes);
  return {
    uri: saved.uri,
    name: "photo.jpg",
    mimeType: "image/jpeg",
    bytes: bytes.length,
    width: saved.width,
    height: saved.height,
  };
}

/** Deletes the temporary copy of an image. */
export function discardImage(uri: string): void {
  try {
    new File(uri).delete();
  } catch {
    // The system can clear the temporary directory first.
  }
}
