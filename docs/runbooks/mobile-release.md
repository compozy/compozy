# Phone app release

The **Mobile release** workflow builds the phone app from one commit of `main` and sends the build to testers. An iOS build goes to TestFlight. An Android build goes to the internal testing track of Google Play. The workflow has no step that publishes the app. A person moves the same build to production in the store.

## Set up once

A repository administrator does these steps.

1. In **Settings → Environments**, create the environment `mobile-release`. GitHub creates a missing environment without protection at the first run, so do this step first.
2. Add at least one required reviewer. Limit the deployment branches to `main`.
3. Add these secrets to the environment.

   | Secret | Holds | Needed for |
   | --- | --- | --- |
   | `EXPO_TOKEN` | An access token of an Expo robot user with the lowest role that can build and submit | iOS, Android |
   | `MOBILE_GOOGLE_SERVICES_JSON` | The text of the `google-services.json` that EAS holds in `GOOGLE_SERVICES_JSON` | Android |

4. Add these variables to the environment. Use the values of the EAS environment `production`. They are not secret.

   | Variable | Holds |
   | --- | --- |
   | `COMPOZY_EAS_PROJECT_ID` | The EAS project ID |
   | `COMPOZY_APPLE_TEAM_ID` | The Apple team ID |

5. In the EAS project, check the credentials of `com.compozy.app`. The workflow cannot create or change them.
   - iOS: the distribution certificate, the provisioning profiles of the app and of its notification extension, and the App Store Connect API key for submissions.
   - Android: the upload keystore, and the Google service account key for submissions.
6. In Play Console, give the service account access to this app only, with the permission to release to testing tracks. Do not give it the permission to release to production. Google Play then also refuses a wrong track.

EAS keeps the store credentials. Do not copy them to GitHub.

## Release a build to testers

1. Select a commit of `main` with green CI. Copy its full SHA.
2. Set the release version in `mobile/app.config.ts` before you select the commit, if the stores already have that version in production. EAS increments the build number.
3. Open **Actions → Mobile release → Run workflow**. Keep the branch `main`. Enter the SHA and select the platform. Leave **build_id** empty.
4. The reviewer compares the commit with the request and approves the environment.
5. Read the summary of the run. It shows the commit, the version, the build number and the EAS build.
6. Repeat for the other platform with the same SHA.

One run at a time works for each platform. A second run waits. A run for the other platform starts immediately.

The workflow stops before the build in these cases: the commit is not on `main`, the SHA is not complete, a secret or a variable is missing, or `mobile/eas.json` of the commit does not use the internal track. The message names the cause.

## Test the build

Install the build from TestFlight and from the internal testing page of Google Play. Walk [the store review scenario](../qa/scenarios/ET-mobile-store-review.md) and [the notification scenario](../qa/scenarios/ET-mobile-push-notifications.md) on real phones. Record the two build numbers.

## Move the build to production

Do this only after the tests pass. Use the build number from the summary. Do not make another build.

- App Store: in App Store Connect, select the build in the version page. Check the privacy answers, and select **Add for Review**. Then select **Submit for Review**.
- Google Play: in **Internal testing**, select **Promote release → Production**. Then open **Publishing overview** and send the changes for review.

[The store folder](../../mobile/store/README.md) holds the text, the answers and the checks before a submission. Change `COMPOZY_CLOUD_MOBILE_MIN_VERSION` only after both stores offer the version. See [Mobile compatibility](cloud/mobile-e2e-staging.md#mobile-compatibility-and-push-rollout).

## Changes that wait for review on Google Play

One upload to Google Play can also send the other waiting changes of the app for review. `mobile/eas.json` sets `changesNotSentForReview` to `true`, so the changes wait until a person sends them in **Publishing overview**.

Google refuses this option for an app whose changes it always reviews automatically. The submission then fails with "The query parameter changesNotSentForReview must not be set". In that case, upload the same AAB by hand in **Internal testing**. Change the option only after the release owner accepts that an upload can start a review. Change the check in the workflow in the same commit.

## Recover

| Problem | Action |
| --- | --- |
| The submission failed and the build finished | Start the workflow again with the same SHA and the EAS build ID as **build_id**. The workflow checks that the build comes from that commit. |
| The run stopped while the build continued | Wait until the build finishes in EAS. Then start the workflow again with its **build_id**. |
| "Runtime version mismatch" | Compare `MOBILE_GOOGLE_SERVICES_JSON` and the two variables with the EAS environment `production`. |
| EAS asks for credentials | Repair them in the EAS project. The workflow runs with frozen credentials. |
| Testers have a bad build | In TestFlight, select **Expire Build**. In Google Play, release a newer build to internal testing. A store never accepts the same build number again. |
| A token leaked | Revoke the robot token in Expo. Create a new one and replace `EXPO_TOKEN`. |
