# Roll back a Cloud release

Find the last compatible production `cloud-v<semver>` tag that passed staging. Dispatch **Compozy Cloud deploy** from `main` with that tag as `rollback_tag`. The production environment reviewer approves the rollback. The workflow redeploys the tagged binary with current environment bindings and repeats the public smoke.

After clients start sending `rotation_id`, select only tags that support rotation recovery on Cloud schema 14.
A legacy replica can revoke a session on a delayed retry. If no compatible tag exists, deploy a forward fix.
Keep legacy replicas outside the refresh pool. Verify that two replicas return the same successor for one delayed retry.
Use a test device and fresh proofs. A device with a revoked session must sign in again.

Keep current signing secrets and any emergency retirements. Keep the current Goose migration history. A version that cannot use the expanded schema requires a forward compatibility fix or a different prior tag. Record the failed and restored revisions in the incident, then check activation and existing computer reconnects.

A tag without the `app.compozy.com` route removes the DNS record of the phone app links. Before you select such a tag, read [Move the app links](deploy.md#move-the-app-links).

Use the [deployment checks](deploy.md#deployment-checks) to confirm the revision and settings on both instances. For emergency changes, [hold ingress](restore.md#hold-ingress) until the smoke checks pass.
