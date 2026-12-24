package main

// pixTrafficReport is the long report of the walkthrough, with the numbers of evidence/route-windows.csv.
const pixTrafficReport = `Serra p95 rose to 2,410 ms. Keep its weight at zero. ` +
	`Costa stayed below the 1% stop line in all four windows.

## What I compared

Four windows of five minutes on 2,000 attempts for each route, from 09:00 to 09:20 BRT.

| Window | Serra timeouts | Serra p95 | Costa timeouts | Costa p95 |
| --- | --- | --- | --- | --- |
| 09:00 | 12 (0.6%) | 690 ms | 4 (0.2%) | 480 ms |
| 09:05 | 26 (1.3%) | 860 ms | 6 (0.3%) | 500 ms |
| 09:10 | 58 (2.9%) | 1,610 ms | 4 (0.2%) | 490 ms |
| 09:15 | 96 (4.8%) | 2,410 ms | 4 (0.2%) | 480 ms |

## What it means

1. **Serra got worse in each window.** The timeouts grew from 12 to 96, and the p95 followed them.
2. **Costa did not change.** Its worst window had six timeouts, so the load of Serra did not reach it.
3. **The fault is in one route.** Both routes had the same number of attempts and the same clients.

## What I recommend

- Keep Serra at 0% until the bank explains the timeouts.
- Use only Costa for the replay.
- Stop the canary when a window has more than 1% timeouts or a p95 above 800 ms.

## What I did not check

The sample has no Serra attempts after 09:20, so it does not show when the route became normal again.`
