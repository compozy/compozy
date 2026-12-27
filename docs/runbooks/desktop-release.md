# Desktop release operations

Stable desktop builds read manifests from the `channel-stable` branch; builds from the v0.3 beta
line read `channel-beta`. `channel-beta` is frozen on the bridge beta (`0.3.0-beta.39`), whose app
reads `channel-stable`, so every older beta reaches stable through that bridge. Stable releases
publish to `channel-stable` only. Each version's app packages remain immutable GitHub release
assets. Publishing or repairing a channel creates one audit commit, then moves the branch
with a compare-and-swap (CAS): the move succeeds only if the branch still has the revision the
operation inspected.

The release workflow is the normal publisher. Use the commands below when rehearsing the authority
or repairing a published channel.

## Required inputs

Set `GITHUB_TOKEN` to a token that can read the release, create Git objects, and update the channel
branch. Set `GITHUB_REPOSITORY` to `owner/name`.

A publish workspace contains:

- an authority directory with the exact desktop artifacts for the release, `compat.json`, and
  `checksums.txt`;
- a channel directory with `latest-mac.yml`, `latest-linux.yml`, and `generation.json`.
  Add `latest.yml` when the release includes Windows.

The authority directory must contain these exact versioned names:

- `CompozyOS-<version>-mac-arm64.dmg`
- `CompozyOS-<version>-mac-arm64.zip`
- `CompozyOS-<version>-mac-x64.dmg`
- `CompozyOS-<version>-mac-x64.zip`
- `CompozyOS-<version>-linux-x64.AppImage`
- `CompozyOS-<version>-linux-x64.deb`

When the release includes Windows, add these files:

- `CompozyOS-<version>-win-x64.exe`
- `CompozyOS-<version>-win-x64.exe.blockmap`

## Windows signing and validation

`WINDOWS_DESKTOP_RELEASE` controls Windows desktop packages in the Release workflow. An unset
variable or `false` skips the Windows desktop build, signing, smoke, and feed. Windows CLI
artifacts and the Windows CI installer tests still run.

Enable Windows for the next release after Microsoft approves the Azure Artifact Signing identity:

1. Create the Certificate Profile in the approved Azure Artifact Signing account.
2. Update `AZURE_CERTIFICATE_PROFILE` to the exact Certificate Profile name.
3. Dispatch Release with `windows_signing_check=true` and the intended release ref, version, and channel.
4. Confirm `Verify Windows Authenticode signatures` passed for the installer, app, and bundled runtime.
5. Set the GitHub Actions repository variable `WINDOWS_DESKTOP_RELEASE` to `true`.

The signing check builds only Windows. It creates no release or tag and uploads no desktop artifacts.

Keep the variable fixed across validation, publication, and any retry for the same version.
Unset the variable or set it to `false` before validating a later release to omit Windows again.

Windows releases are built on `windows-latest` with the repository-pinned Electron and
`electron-builder`. Production signing uses its native Azure Trusted Signing integration and the
existing organization secrets `AZURE_TENANT_ID`, `AZURE_CLIENT_ID`, `AZURE_CLIENT_SECRET`,
`AZURE_CODE_SIGNING_ACCOUNT` and `AZURE_CERTIFICATE_PROFILE`. Grant this repository access to
those secrets; no new PFX certificate or password is required.

Set repository variables `AZURE_SIGNING_ENDPOINT` to the account's regional HTTPS endpoint and
`AZURE_PUBLISHER_NAME` to the certificate's exact Common Name (CN). These are public signer
metadata, not authentication credentials. The publisher is embedded in `app-update.yml` so
Electron can verify subsequent installers. Authentication credentials stay in the runner environment.
The release job fails on missing configuration or invalid Authenticode signatures on the installer,
Electron executable or bundled `compozy.exe`. Never use the ephemeral CI certificate for a public release.

After signing the runtime, the packaging hook regenerates its bundled SHA-256 manifest. The
channel publishes `latest.yml`; the exact installer and its blockmap join the existing checksum
catalog and immutable release assets. Reading historical channel commits tolerates an absent
Windows manifest. Publications that include Windows require it.

PR CI installs signed baseline and next-version NSIS fixtures with an ephemeral trusted certificate,
then exercises real Electron startup, named-pipe CLI control, native update and retained data.
Release and dry-run smoke jobs install the transferred artifact on a fresh Windows runner.

For a local Windows build, install the repository-pinned Go, Bun and Git tools, then run:

```powershell
bun install --frozen-lockfile
bunx turbo run build --filter=compozy-web
bun run --cwd desktop build
```

Local packages are unsigned unless signing credentials are supplied. The production release job
requires signing; it does not silently publish an unsigned Windows package.

## Touch ID and the provisioning profile

The Mac app keeps the key that approves password requests in a keychain group. macOS lets an app use
that group only if a Developer ID provisioning profile authorizes it. The release adds the entitlement
and the profile together, or neither of them:

- Without the secret `APPLE_PROVISIONING_PROFILE`, the release continues. The Mac app has no keychain
  entitlement, and its setup page tells the person to approve in a browser or on a phone.
- With the secret, `Generate release builder configuration` checks the team, the app, the keychain
  group, the profile type, and the expiry date. A wrong profile stops the build before the signature.

Create the profile in the Compozy, LLC team, after the release signs with that team. A release signed by the
Gennera team ships without a profile.

An Account Holder or Admin of the Apple Developer team creates the profile one time:

1. Open [Certificates, Identifiers & Profiles](https://developer.apple.com/account/resources) and select
   **Identifiers**.
2. Find the explicit App ID `com.compozy.os`. If it does not exist, select **+**, **App IDs**, **App**,
   **Explicit**, and register it. Do not create a different bundle ID.
3. Leave the capabilities as they are. The keychain group needs no capability in the portal, because each
   profile authorizes the groups that start with the team ID.
4. Select **Profiles**, then **+**. Under **Distribution**, select **Developer ID**, then **Continue**.
   Do not select a development or a Mac App Store profile.
5. Select the App ID `com.compozy.os`.
6. Select the **Developer ID Application** certificate that `APPLE_CERTIFICATE` contains. If the list
   shows more than one, compare the expiry dates. A profile with a different certificate stops the app.
7. Give the profile the name `CompozyOS Developer ID`, select **Generate**, and download it.
8. Encode the file and save it as the GitHub Actions secret `APPLE_PROVISIONING_PROFILE`, in the same
   place as `APPLE_CERTIFICATE`:

   ```bash
   base64 -i CompozyOS_Developer_ID.provisionprofile | gh secret set APPLE_PROVISIONING_PROFILE --repo compozy/compozy
   ```

9. Run the [macOS signing check](#macos-signing-check). Open the downloaded app on a Mac, go to
   **Vault → 1Password**, and set up the device.

macOS checks the profile at each start of the app. An app with an expired profile does not start, also
when it is already installed. Apple gives a Developer ID profile 18 years. Record the date. Create a new
profile when you replace the certificate.

After a release with the profile, do not remove the secret. The next version could not use the keys that
the Mac app keeps, and each Mac would need another way to approve.

References: [Developer ID](https://developer.apple.com/support/developer-id/),
[provisioning profiles (TN3125)](https://developer.apple.com/documentation/technotes/tn3125-inside-code-signing-provisioning-profiles),
[Electron `app.configureWebAuthn`](https://www.electronjs.org/docs/latest/api/app#appconfigurewebauthnoptions-macos).

## macOS signing check

Use this check to test a signed macOS app before a release. For example, macOS keychain access depends on the signature.

1. Dispatch Release with `macos_signing_check=true` and the intended release ref, version, and channel.
   Leave `windows_signing_check` off. Together, the two checks leave no app to build.
2. Confirm `Verify macOS provenance and updater archive` passed.
3. Download the run artifact `macos-signing-check-<version>`. GitHub keeps it for seven days.
4. Confirm `Open the signed macOS app` passed. The step starts the signed app and waits for its runtime.

The check builds, signs, and notarizes only the macOS arm64 app. It creates no release or tag and
uploads no release artifacts. A second run with the same version from the same branch cancels the first.

The artifact contains the app archive and `web-dist.zip`. The app embeds the pinned web assets, which can be
older than the release ref. To test the web UI of that ref, extract `web-dist.zip` and set
`COMPOZY_WEB_DIST_DIR` to its `dist` folder before you start the daemon.

## Publish a generation

```bash
go run ./cmd/compozy-desktop-release publish \
  --operation-id "desktop-release-<version>-publish" \
  --channel stable \
  --version "<version>" \
  --repository "$GITHUB_REPOSITORY" \
  --asset-dir .artifacts/authority \
  --channel-dir .artifacts/channel \
  -o json
```

Pass `--without-windows` when the release omits Windows desktop packages. Publish verifies the exact
local inventory and checksum catalog, then uploads or verifies every immutable release asset. It
commits the applicable manifests and `generation.json`, then moves `channel-<channel>`. The JSON result contains `operation`, `channel_ref_before`,
`channel_ref_after`, `verified_inventory`, `audit_commit`, and `outcome`.

Keep the operation ID stable when retrying an interrupted publish. The same ID converges to
`already_completed` instead of creating another channel flip.

The release's `compat.json` carries `min_app_version`: the oldest app live on any channel the
release serves. A stable release also serves the frozen `channel-beta`, because the bridge app
installed from it reads `channel-stable`:

```bash
go run ./cmd/compozy-desktop-release compatibility-channels --channel stable
# {"channels":["stable","beta"]}
go run ./cmd/compozy-desktop-release min-app-version --version <version> \
  --live <channel-stable version, empty when unpublished> --live <channel-beta version>
```

## Leave the beta line through the bridge

An installed beta runs an updater that only accepts newer betas of its own line, and its app reads
`channel-beta`. The bridge release moves those installs onto `channel-stable` once:

1. Merge the stable tooling to `main` while `RELEASE_AUTO_CHANNEL` is still `beta`.
2. Dispatch the release workflow with `release_version=0.3.0-beta.39`, `release_channel=beta`,
   and `desktop_feed=stable`. It publishes a beta prerelease and its `channel-beta` generation,
   and its app reads `channel-stable`.
3. Set `RELEASE_AUTO_CHANNEL=stable` and merge the stable release PR. Its generation lands on
   `channel-stable`.

Older betas update to the bridge, and the bridge updates to stable. Never publish to
`channel-beta` again; a later generation there would break the bridge for installs that have not
reached it yet.

## Select a known-good generation

Only a channel commit with the exact audit line `known_good=true` is eligible. Inspect the ordered
history and its generation record:

```bash
git fetch origin channel-stable
git log --format=fuller origin/channel-stable -- desktop/generation.json
git show <commit>:desktop/generation.json
```

Confirm the requested `version`, `operation_id`, `published_at`, and `min_app_version`. Also
confirm that the versioned GitHub release still contains every package plus `compat.json`. Repair
refuses a generation with missing or empty assets.

## Repair the channel

```bash
go run ./cmd/compozy-desktop-release repair \
  --operation-id "desktop-release-<version>-repair-<incident-id>" \
  --channel stable \
  --version "<known-good-version>" \
  --repository "$GITHUB_REPOSITORY" \
  -o json
```

Repair copies the verified known-good manifest set into a new audit commit and CAS-moves the channel
to that commit. Repair each affected channel separately. It does not mutate the older commit or the versioned release.

## Recover from `channel_cas_conflict`

`channel_cas_conflict` means another publisher moved the branch after this operation read it.
Do not force-push or replay with a new operation ID immediately.

1. Fetch the conflicting `channel-<channel>` branch and inspect its latest `desktop/generation.json`.
2. If it already records your operation ID, retry the same command and accept
   `already_completed`.
3. If another valid operation won, decide whether that generation should remain live.
4. Publish the newer intended generation or run `repair` against a verified known-good version
   with a new incident-scoped operation ID.

The other deterministic failures are `inventory_incomplete` for a missing or empty required asset
and `verification_failed` for invalid versions, manifests, checksums, compatibility, or GitHub
responses.

## Inspect the live channel

```bash
git fetch origin channel-stable channel-beta
git rev-parse origin/channel-stable origin/channel-beta
git show origin/channel-stable:desktop/generation.json
git show origin/channel-stable:desktop/latest-mac.yml
git show origin/channel-stable:desktop/latest-linux.yml
# If the release includes Windows:
git show origin/channel-stable:desktop/latest.yml
```

The branch SHA must equal the command's `channel_ref_after` and `audit_commit`. The manifests
must name one version and point only to immutable
`https://github.com/<owner>/<repo>/releases/download/v<version>/...` assets.

The one-time Electron cutover already removed the retired distribution bucket and DNS record. They
are not part of recurring release operations and must not be recreated as a fallback. Abandoned
installs fail their own checks until the operator downloads the current GitHub release.
