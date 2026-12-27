# Desktop release credential custody

The desktop release workflow is the only place that may use production publication and signing credentials. Local QA, draft rehearsals, packages, logs, artifacts, and operator homes must never contain them.

## Credential inventory

- `RELEASE_TOKEN`: GitHub release asset and channel publication authority; it is also the fallback
  web-assets publication authority when the dedicated token is unavailable.
- `COMPOZY_WEB_ASSETS_TOKEN`: preferred web-assets module publication authority for an explicit
  release whose source branch has a stale deterministic Web build pin.
- `APPLE_PROVISIONING_PROFILE`: optional Developer ID provisioning profile of `com.compozy.os`, in base64.
  It authorizes the keychain group that holds the Touch ID keys of the Mac app. The profile is not
  secret material, but a wrong one stops the app at start. Create and replace it with the
  [profile steps](desktop-release.md#touch-id-and-the-provisioning-profile).
- `APPLE_CERTIFICATE` and `APPLE_CERTIFICATE_PASSWORD`: macOS signing identity.
- `APPLE_ID`, `APPLE_PASSWORD` and `APPLE_TEAM_ID` authorize notarization. Release maps `APPLE_PASSWORD` to `APPLE_APP_SPECIFIC_PASSWORD`.
- The workflow does not read `APPLE_SIGNING_IDENTITY` or `APPLE_API_KEY*`. GoReleaser and electron-builder use the same PKCS#12 identity.
- GitHub Actions OIDC: keyless Sigstore identity for signed compatibility catalogs; there is no exported private key to back up.

Limit GitHub Actions secret access to the release workflow. Keep source credentials in the approved encrypted backup system.
Give at least two authorized release administrators recovery access. Record owners, expiration dates and the last recovery check without secret values.

## Access review

Before a public beta:

1. Confirm the protected environment requires approval and grants access only to current release administrators.
2. Confirm branch and tag protections still constrain the release workflow.
3. Confirm the encrypted backup inventory can restore the Apple signing identity and notarization credentials.
4. Run the release rehearsal without production secrets and prove it fails before build or publication.

## Change the Apple team

The Gennera certificate expires on **2027-02-01 at 22:12 UTC** (19:12 in São Paulo).
Keep the existing secrets through [the bridge release](desktop-release.md#move-the-mac-app-to-compozy-llc).
Confirm the bridge accepts both teams before rotation. Use the bridge rollback plan if the new credentials fail. Do not revoke the old certificate during this migration.

### Prepare the Compozy identity

1. As Account Holder, select Compozy, LLC (`2TRP2P2Q2A`) in [Apple Developer](https://developer.apple.com/help/account/certificates/create-developer-id-certificates/).
2. On the secure signing Mac, use Keychain Access → Certificate Assistant → Request a Certificate From a Certificate Authority.
3. Save the certificate signing request to disk. Keep its private key on that Mac.
4. In Certificates, Identifiers & Profiles, select Certificates → Add → Developer ID Application. Choose the application certificate for direct distribution.
5. Upload the request. Select Continue. Download the certificate. Install it in the keychain that holds its private key.
6. Export the identity with its private key from My Certificates as a password-protected `.p12` file.
7. Store the file and password in the approved encrypted backup system. Create an [app-specific password](https://support.apple.com/en-us/102654) for notarization.

### Replace the GitHub Actions secrets

1. Pause publication and retries. Confirm that the encrypted backup contains the previous set. GitHub cannot return existing secret values.
2. Confirm the [second release controls](desktop-release.md#release-2--compozy-llc) protect both discovery paths.
3. Use Settings → Secrets and variables → Actions. Update each secret at its current repository or organization scope.
4. Set `APPLE_CERTIFICATE` to the single-line base64 encoding of the new PKCS#12 file. Set `APPLE_CERTIFICATE_PASSWORD` to its export password.
5. Set `APPLE_ID` to the authorized Apple Account. Set `APPLE_PASSWORD` to its app-specific password. Set `APPLE_TEAM_ID` to `2TRP2P2Q2A`.
6. If Touch ID ships, replace `APPLE_PROVISIONING_PROFILE` with the matching base64 Developer ID profile before enabling it.
   Verify the team, app identifier, expiration and Keychain group. Never reuse a Gennera profile or access group.
7. Run `macos_signing_check=true` on the second release ref. Verify notarization and launch. Check both CLI archives before publication.
8. If verification fails, stop publication. Restore the previous complete set only if valid and compatible with the bridge ref.
   Otherwise keep the bridge live and correct the new credentials. Never mix teams or print secrets in a log.

Users may see new permission and Keychain dialogs. Test existing browser logins and recovery before enabling a new Keychain group.
The signing change alone cannot migrate a device key.

## Rotation

For the Apple team migration, use [the separate procedure](#change-the-apple-team). Preserve the old certificate.

Rotate a credential immediately after suspected exposure, an administrator departure, or an authority change. Otherwise rehearse rotation with non-production material at least once per quarter.

1. Create the replacement in its owning service and add it to the protected environment.
2. Run a draft release and verify code signing, notarization, catalog signature, immutable assets, and channel CAS without moving the production channel.
3. Revoke the old credential only after the draft evidence passes.
4. Refresh the encrypted backup and access record, then record the rotation date and approvers.

If verification fails, leave the production channel unchanged, revoke any exposed credential, preserve the audit evidence, and stop the release.
