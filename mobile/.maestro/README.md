# App E2E flows

Each file in `flows/` is one E2E case of the app. `subflows/` holds the steps that the cases share. EAS Workflows runs them against the [staging stack](../../docs/runbooks/cloud/mobile-e2e-staging.md).

## Add a flow

- Name the file after the case, for example `flows/e2e-003-sessions.yml`.
- Set the tag `ios`, `android`, or both. A flow without one of these tags does not run in CI.
- Start with `../subflows/fresh-start.yml` and `../subflows/sign-in.yml`. End with `../subflows/sign-out.yml`, so that no device stays on the fixture account.
- iOS and Android share one demo computer. A flow that stops or changes a session starts its own with `../subflows/start-session.yml`.

## Run on a simulator

Install an `e2e` build on a booted simulator. Then run these commands from `mobile/`:

```sh
export MAESTRO_APP_ID=com.compozy.app.preview MAESTRO_APP_SCHEME=compozy-preview
export MAESTRO_FIXTURE_EMAIL=... MAESTRO_FIXTURE_ACCESS_CODE=...
node .maestro/scripts/sim-helper.mjs start
maestro test --include-tags ios .maestro
```

`sim-helper.mjs` enrolls Face ID and sends a match. `biometrics.js` calls it from a flow.

`<scheme>://e2e/clock-skew?ms=<milliseconds>` moves the app clock forward at the next return from the background. Only a build with `EXPO_PUBLIC_E2E=1` reads this link.

`<scheme>://e2e/push-target` makes the app send its public push key and the IDs of one waiting permission request to the helper. The helper then encrypts a notification for that key and sends it with `simctl push`. `push.js` calls it from a flow. Some Xcode versions do not run the Notification Service Extension for `simctl push`. The banner then shows the generic text, and E2E-011 fails at "E2E decrypted title".

Maestro grants all permissions at launch, so the app does not offer notifications. A flow that needs the offer starts the app with `notifications: unset` and passes `NOTIFICATIONS: allow` to `sign-in.yml`.

## Run the purchase flows

The flows with the tag `store` buy a subscription, so CI does not run them. EAS simulators have no StoreKit test session, and Compozy Cloud does not accept a RevenueCat Test Store purchase. Run them on a Mac:

1. In the RevenueCat staging project, add the StoreKit test certificate of your StoreKit configuration file. The file needs the products of `mobile/store/`.
2. Run the staging build from Xcode with that StoreKit configuration file.
3. Sign in one time to staging with a new account of the fixture domain, and link a test computer to it. Leave the account on the Free plan.
4. Start the helper with the test computer, then run the flows in this order. E2E-007 deletes the account.

   ```sh
   export MAESTRO_PURCHASE_EMAIL=... COMPOZY_HOME=<home of the test computer>
   node .maestro/scripts/sim-helper.mjs start
   maestro test .maestro/flows/e2e-002-purchase-and-guide.yml
   maestro test .maestro/flows/e2e-007-delete-account-pro.yml
   ```

## Run the password approval flow

The flow with the tag `passwords` approves the use of a 1Password field, so it needs a computer that can ask for one. The staging demo computer cannot, so CI does not run the flow. A daemon with the build tag `integration` has a synthetic 1Password connection: the vault `Agents` with the item `Demo` and its field `password`. No 1Password account is necessary. Run the flow on a Mac, from the root of the repository. Use a shell that is not a CompozyOS session, because an agent cannot confirm a device.

1. Build the daemon and the mock agent, and select a new home.

   ```sh
   go build -tags integration -o bin/compozy-credentials ./cmd/compozy
   go build -o bin/acpmock-driver ./internal/testutil/acpmock/cmd/acpmock-driver
   export COMPOZY_BIN="$PWD/bin/compozy-credentials" COMPOZY_HOME="$(mktemp -d)"
   export COMPOZY_CLOUD_URL=https://staging.cloud.compozy.com COMPOZY_TEST_CREDENTIAL_SOURCE=1
   ```

2. Add the mock agent. It uses the fixture of the web E2E test. For the prompt `log in to the demo`, it calls `compozy__credential_request`. After the approval, it runs the same command and writes `The demo command finished.`

   ```sh
   mkdir -p "$COMPOZY_HOME/agents/credential-dock" "$COMPOZY_HOME/demo-project"
   cat > "$COMPOZY_HOME/config.toml" <<EOF
   [http]
   port = 47933

   [providers.acpmock]
   command = "$PWD/bin/acpmock-driver"
   display_name = "ACP Mock"
   harness = "acp"
   auth_mode = "none"
   none_security = "local_transport"
   EOF
   cat > "$COMPOZY_HOME/agents/credential-dock/AGENT.md" <<EOF
   ---
   name: credential-dock
   provider: acpmock
   command: $PWD/bin/acpmock-driver --fixture $PWD/internal/testutil/acpmock/testdata/browser_credential_dock_fixture.json --agent credential-dock
   permissions: approve-all
   ---

   You are credential-dock.
   EOF
   ```

3. Start the daemon and link it to the fixture account. The account needs Pro. Stop its other computers: the new session sheet must find only this one.

   ```sh
   "$COMPOZY_BIN" daemon start
   "$COMPOZY_BIN" workspace add "$COMPOZY_HOME/demo-project" --name demo-project --default-agent credential-dock
   "$COMPOZY_BIN" credential source status
   "$COMPOZY_BIN" remote link
   "$COMPOZY_BIN" remote enable
   "$COMPOZY_BIN" remote cloud-route enable
   ```

   `credential source status` must show the vault `Agents`. `remote link` prints an address. Open it, select **Google**, and use the fixture account.

4. Start the helper from the same shell, then run the flow. Set the variables of "Run on a simulator" first. A helper that already runs keeps its old computer, so stop it before you start this one.

   ```sh
   cd mobile
   node .maestro/scripts/sim-helper.mjs start
   maestro test .maestro/flows/e2e-013-password-approval.yml
   ```

The sign-out at the end removes the only approval device. Before the next run, reset the devices with the synthetic token of `internal/daemon/credentials_integration.go`:

```sh
printf %s synthetic-e2e-service-account-token |
  "$COMPOZY_BIN" credential source connect --token-stdin --reset-approvers
```

The simulator has no Secure Enclave, and its software key signs without a system check. The scenario [ET-credential-approval-phone](../../docs/qa/scenarios/ET-credential-approval-phone.md) covers Face ID on a real phone.
