import { Directory, Paths } from "expo-file-system";
import { Image } from "expo-image";

/** Where the photo picker and the encoder write the photos of a prompt. */
const PHOTO_DIRECTORIES = ["ImagePicker", "ImageManipulator"];

/**
 * Deletes the image files of earlier launches (Business Rule 35). Call it once at launch, before the
 * user can add a photo. A draft keeps its text only, so nothing refers to these files:
 * - Photos of a prompt that was open when the app ended.
 * - The disk cache of `expo-image`. Earlier versions of the app wrote session images to it.
 */
export async function deleteImageFiles(nextForeground: () => Promise<void>): Promise<void> {
  for (const name of PHOTO_DIRECTORIES) {
    try {
      const directory = new Directory(Paths.cache, name);
      if (directory.exists) directory.delete();
    } catch {
      // The next launch deletes it.
    }
  }
  if (await Image.clearDiskCache()) return;
  // Android clears the cache only while the app has a screen. A push can start the app without one.
  await nextForeground();
  await Image.clearDiskCache();
}
