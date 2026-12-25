# Respond to hosted tunnel exhaustion

Review capacity at 700 allocated tunnels and page at 900. Compare the cloud gauge with Cloudflare's inventory for the same environment. Look for stuck `provisioning` or `deleting` rows and API rate limits. Verify that the normal sweeper is running. A sweep can delete failed or expired generations, tunnels for unlinked or suspended accounts and tunnels offline for 14 days.

Use the admin console to inspect a hostname or mark it for removal through the generation fence. Check ownership and current generation before touching a DNS record or named tunnel. If demand still approaches the Cloudflare account limit, coordinate capacity with Cloudflare before accepting more hosted routes. Record resulting errors and update the public incident.

## Cloudflare API limit

Cloudflare accepts 1,200 API requests in five minutes for one token. After the limit it refuses every request of that token for up to five minutes. A connected computer keeps its route during this time. New routes, plan changes and deletions wait.

The service reads the connector token of a route at most one time in 30 minutes on each replica. It stops its own calls until the time that Cloudflare gives. Hosts receive HTTP 503 with `Retry-After` and try again. The alert uses `cloud_hosted_provider_failures_total` with the reason `rate_limited`.

1. Look for another consumer of the same API token, for example a script or a second environment.
2. Compare the number of `provisioning` and `deleting` rows with the previous hour. Each one needs several API calls.
3. Wait five minutes before you do manual work in the Cloudflare API. Each call during the block uses the next allowance.
4. If the limit returns with a normal number of rows, ask Cloudflare for a higher limit.
