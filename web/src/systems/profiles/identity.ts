// Narrow public entry for the look of a profile.
//
// The map loads only this part. The full barrel (`@/systems/profiles`) also loads the reads of the
// profiles, which the map and its prototypes do not need.

export { profileSpriteUrl } from "./lib/profile-identity";
