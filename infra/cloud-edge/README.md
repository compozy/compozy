# Compozy Cloud edge

The Worker routes requests to two named Cloudflare Container instances, `cloud-0`
and `cloud-1`. It checks `GET /healthz` before forwarding and tries the second
instance when the first is unready. A `GET` or `HEAD` request accepts a check that
is less than one second old, and moves to the second instance when the first one
fails. All other methods check the instance each time, and the Worker never sends
them twice. The cron checks both instances every minute and starts sleeping
instances through the Container binding. The Go image serves HTTP on port 8080.

Computer-key routes with a computer ID in the path use that ID for affinity. The
control-link WebSocket and browser token redemption carry the ID as
`?computer_id=<id>` for routing. The Go service still authenticates each request.
Link enrollment uses the ready pool until a computer ID exists.

The Go service receives `X-Compozy-Client-IP` from Cloudflare's
`CF-Connecting-IP` and `X-Compozy-Location` from the available city, region and
country fields, in that order. Location components are percent-encoded UTF-8
and joined by `, `. Decode with `url.PathUnescape` in Go. The Worker removes the
corresponding inbound headers when Cloudflare metadata is absent. Consumers
trust these headers only on the Worker-to-Container ingress.

`wrangler.toml` binds separate Container pools to the production and staging
custom domains. The cloud deploy workflow provisions the Docker image and
injects the Go service's runtime configuration per environment.

## App links

The Worker serves the two files of [`infra/app-links`](../app-links/README.md) on
`app.compozy.com`. iOS and Android read them before they open the phone app from a link. Every
other path of that host answers 404. A request for these files uses no container, and a
maintenance hold does not stop it.

The production route in `wrangler.toml` owns the DNS record of the host. Read
[Move the app links](../../docs/runbooks/cloud/deploy.md#move-the-app-links) before the first
deploy with this route and before a rollback to an earlier release.

## Fixture sign-in provider

`src/fixture-oidc.ts` is a separate Worker for staging. Mobile E2E runs sign in through it in
place of Google. `wrangler.fixture-oidc.toml` holds its configuration. The cloud deploy workflow
does not deploy it. Follow the
[mobile E2E staging runbook](../../docs/runbooks/cloud/mobile-e2e-staging.md).
