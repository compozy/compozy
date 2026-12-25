export const SESSION_ATTACHMENT_IMAGE_MAX_HEIGHT = 168;
export const SESSION_ATTACHMENT_IMAGE_MAX_WIDTH = 280;
export const SESSION_ATTACHMENT_FILE_HEIGHT = 36;
export const SESSION_ATTACHMENT_GALLERY_GAP = 4;

/** The size that a loaded image takes in its frame. An unknown size gets the 4:3 shape of the frame. */
export function sessionAttachmentImageSize(
  width?: number,
  height?: number
): { width: number; height: number } {
  const natural =
    width && height && width > 0 && height > 0
      ? { width, height }
      : {
          width: (SESSION_ATTACHMENT_IMAGE_MAX_HEIGHT * 4) / 3,
          height: SESSION_ATTACHMENT_IMAGE_MAX_HEIGHT,
        };
  const scale = Math.min(
    1,
    SESSION_ATTACHMENT_IMAGE_MAX_WIDTH / natural.width,
    SESSION_ATTACHMENT_IMAGE_MAX_HEIGHT / natural.height
  );
  return { width: natural.width * scale, height: natural.height * scale };
}
