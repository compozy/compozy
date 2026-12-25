import rootPackage from "../../../../package.json";

/**
 * The release that this checkout belongs to. Only a build and `next dev` use it, when GitHub does
 * not answer. Each release pull request updates the version, so no person maintains it here.
 */
export const FALLBACK_RELEASE_TAG = `v${rootPackage.version}`;
