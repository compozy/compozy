# Monitor and page for Compozy Cloud

Grafana Cloud receives Prometheus remote write once a minute. Select `env="production"` for paging. Staging and production use separate credentials and share the hosted stack. Counters and link counts are per replica. Use `sum` for counters and live control links, and `max` for database-wide gauges reported by both replicas.

| Alert | Production rule | Action |
| --- | --- | --- |
| Availability | Below 99 percent over five minutes for health or activation | Page |
| Sign-in failures | At least 3 errors and more than 5 percent errors over 15 minutes | Page |
| Sign-in refusals | More than half of at least 20 attempts in 15 minutes | Warn |
| Cloud replicas | Fewer than two instances for ten minutes | Warn |
| Stripe webhook failures | At least one server failure in 15 minutes | Page |
| Hosted tunnels | 700 allocated | Warn |
| Hosted tunnels | 900 allocated | Page |
| Database latency | p95 above 200 ms | Page |
| Grant latency | p95 above 300 ms | Warn |
| Request errors | HTTP 5xx share above 2 percent over ten minutes | Page |
| Handler panics | At least one in 15 minutes | Warn |
| Database pool | Requests waited more than 5 seconds in total for a connection in five minutes | Warn |
| Database pool | At least one request gave up its wait for a connection in five minutes | Page |
| Cloudflare API limit | At least one refused hosted route call in 15 minutes | Page |
| Store webhook failures | At least one in 15 minutes | Page |
| Store sync failures | More than 3 in one hour | Warn |
| Rejected phone pushes | At least 5 in 15 minutes for one platform | Warn |
| Phone push queue | More than 100 waiting for ten minutes | Warn |
| Security event backup | No success for 3 hours | Page |
| Database dump | No success for 26 hours | Page |

Use these Grafana expressions with a one-minute evaluation interval. Set a no-data alert on the production receiver or heartbeat so a failed exporter is visible.

```promql
count(count by (instance) (cloud_control_links{env="production"})) < 2

sum(increase(cloud_sign_ins_total{env="production"}[15m])) >= 20
and
sum(increase(cloud_sign_ins_total{env="production",result="rejected"}[15m]))
  / clamp_min(sum(increase(cloud_sign_ins_total{env="production"}[15m])), 1) > 0.5

sum(increase(cloud_sign_ins_total{env="production",result="error"}[15m])) >= 3
and
sum(increase(cloud_sign_ins_total{env="production",result="error"}[15m]))
  / clamp_min(sum(increase(cloud_sign_ins_total{env="production"}[15m])), 1) > 0.05

sum(increase(cloud_stripe_webhook_failures_total{env="production"}[15m])) > 0

max(cloud_tunnels_allocated{env="production"}) >= 700
max(cloud_tunnels_allocated{env="production"}) >= 900

histogram_quantile(0.95, sum by (le) (rate(cloud_db_latency_seconds_bucket{env="production"}[5m]))) > 0.2
histogram_quantile(0.95, sum by (le) (rate(cloud_grant_latency_seconds_bucket{env="production"}[5m]))) > 0.3

sum(increase(cloud_http_requests_total{env="production",status_class="5xx"}[10m]))
  / clamp_min(sum(increase(cloud_http_requests_total{env="production"}[10m])), 1) > 0.02
sum(increase(cloud_request_panics_total{env="production"}[15m])) > 0

sum(increase(cloud_db_pool_wait_seconds_total{env="production"}[5m])) > 5
sum(increase(cloud_db_pool_canceled_waits_total{env="production"}[5m])) > 0

sum(increase(cloud_hosted_provider_failures_total{env="production",reason="rate_limited"}[15m])) > 0

sum(increase(store_webhook_total{env="production",result="failed"}[15m])) > 0
sum(increase(store_sync_failures_total{env="production"}[1h])) > 3

sum by (platform) (increase(push_send_total{env="production",result="rejected"}[15m])) >= 5
min_over_time(max(push_outbox_depth{env="production"})[10m:1m]) > 100

time() - max(last_over_time(cloud_backup_last_success_timestamp_seconds{env="production",kind="security-events"}[1d])) > 3 * 3600
time() - max(last_over_time(cloud_backup_last_success_timestamp_seconds{env="production",kind="dump"}[3d])) > 26 * 3600
```

Set the two backup rules to alert on no data, because a backup that never ran sends no sample. The backup workflow sends the time of each success when its `cloud-backups-<environment>` GitHub environment has the [Grafana values](restore.md).

`cloud_http_requests_total` counts each request under its registered route and status class. `cloud_http_response_seconds` measures the time to the response status, so an event stream does not raise it.

The 7-day activation share is calculated by provider for accounts created in the last 30 days. An account qualifies when a linked computer reports a valid session mint, or an enrolled installation is seen on a later UTC day, within seven days of account creation.

The Sentry project is `compozy-cloud`. Route incidents by `environment`. Events carry an operation label and, when supplied by the cloud client, a bounded client version and platform. Use the request correlation in private operational logs if additional investigation is needed.

Use Workers Logs for the cloud Worker and its containers. Invocation logs stay off to exclude callback URLs. Check the cost and retention of the active plan. Confirm that both instances send logs after rollout.

## Find the cause of a failure

The service writes JSON log lines to standard error. A line for a failed operation has a `cause` field. The field never contains an address, a credential or the text of an error.

| Cause | Meaning |
| --- | --- |
| `postgres_<code>` | Postgres refused the operation with this SQLSTATE. `postgres_53300` means too many connections, and `postgres_57014` means a statement timeout. |
| `postgres_connect`, `network` | The service could not reach the database or another host. |
| `deadline` | The operation used its complete time. Check the pool gauges first. |
| `stripe_<status>`, `revenuecat_<status>`, `resend_<status>`, `cloudflare_<status>`, `grafana_<status>` | The provider answered with this HTTP status. |
| `<provider>_unreachable` | The provider did not answer. |
| `canceled` | The client closed its request, or the replica closed. |
| `other` | The error has no known class. Use the message, the route and the Sentry operation. |

`Sign-in provider request failed` names the endpoint and the answer of Google, GitHub or Apple. `Cloud request handler panicked` has the route and the stack.

## Database connections

Each replica keeps up to 20 connections for requests and two more connections for its readiness check. Set the GitHub environment variable `COMPOZY_CLOUD_DATABASE_MAX_CONNS` to change the first number. The total of both replicas, twice during a deploy, must stay below the limit of the Neon pooler.

`cloud_db_pool_in_use`, `cloud_db_pool_idle` and `cloud_db_pool_max` show the pool of one replica. Requests wait when `cloud_db_pool_in_use` reaches `cloud_db_pool_max`. Look for `postgres_57014`, `postgres_55P03` and `postgres_25P03` in the logs. They mean that a statement, a lock or an idle transaction reached its time limit. Correct the slow operation before you raise the number of connections.

## Better Stack

- Unpause monitor `5285073` for `https://cloud.compozy.com/healthz` and monitor `5285075` for `https://cloud.compozy.com/activate` after the first production smoke. Both run every 180 seconds from US and EU with 120 seconds of confirmation. Verify notification delivery to the operator's email.
- Until the paid plan is authorized, route Grafana alerts to the operator's email and keep the Better Stack email contact enabled. The current check cadence is a degraded availability signal for the five-minute target.
- Before stable, enable the paid configuration for a one-minute availability check, `status.compozy.com`, and phone paging. Create the public status page in the **Compozy** team, bind its custom domain using Better Stack's DNS instructions, add both checks, and verify a test incident and call. Route Grafana alerts to the team's incoming-webhook integration and assign the operator's on-call schedule. Publish and resolve incidents on the status page.
