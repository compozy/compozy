#!/usr/bin/env python3
"""Report Turbo receipts and audit one deterministic cached test task cold."""
import hashlib
import json
import os
from pathlib import Path
import subprocess

files = [Path(path) for path in json.loads(Path('.turbo/ci-receipts.json').read_text())]
if not files:
    raise RuntimeError('No Turbo receipts recorded for this frontend lane')
tasks = []
for file in files:
    tasks.extend(json.loads(file.read_text()).get('tasks', []))
hits = [task for task in tasks if task.get('cache', {}).get('status') == 'HIT']
lines = [f'Turbo: {len(hits)} cache hits across {len(tasks)} task receipts.']
for task in tasks:
    execution = task.get('execution', {})
    start, end = execution.get('startTime'), execution.get('endTime')
    duration = f'{(end - start) / 1000:.2f}s' if isinstance(start, (int, float)) and isinstance(end, (int, float)) else 'unavailable'
    lines.append(f"- {task['taskId']}: {task.get('cache', {}).get('status', 'unknown')}; observed execution {duration}")
lines.append('Avoided runtime is not estimated without recorded cold durations.')
print('\n'.join(lines))
if os.environ.get('GITHUB_STEP_SUMMARY'):
    with open(os.environ['GITHUB_STEP_SUMMARY'], 'a') as summary:
        summary.write('\n'.join(lines) + '\n')

candidates = {task['package'] for task in hits if task.get('task') == 'test'}
event_name = os.environ.get('GITHUB_EVENT_NAME', '')
force_audit = os.environ.get('CI_TURBO_COLD_AUDIT') == '1'
if not candidates:
    print('Cold cache audit: no cached test task in this lane.')
elif event_name == 'pull_request' and not force_audit:
    print('Cold cache audit: skipped on pull_request (audited on main and scheduled runs).')
else:
    seed = os.environ.get('GITHUB_SHA', '')
    package = min(candidates, key=lambda name: hashlib.sha256((seed + name).encode()).hexdigest())
    shard = os.environ.get('CI_WEB_SHARD', '')
    test_args = []
    run_audit = True
    if package == 'compozy-web' and shard:
        parts = shard.split('/', 1)
        if len(parts) == 2 and parts[0].isdigit() and parts[1].isdigit() and int(parts[1]) > 0:
            shard_index, shard_total = int(parts[0]), int(parts[1])
            selected_shard = (int(hashlib.sha256((seed + package).encode()).hexdigest(), 16) % shard_total) + 1
            if shard_index != selected_shard:
                print(f'Cold cache audit: deferred to shard {selected_shard}/{shard_total} for this commit.')
                run_audit = False
        test_args = ['--', '--shard=' + shard, '--maxWorkers=75%']
    if run_audit:
        print(f'Cold cache audit: {package}#test', flush=True)
        subprocess.run(['bunx', '--no-install', 'turbo', 'run', 'test', '--filter=' + package,
                        '--cache=', '--concurrency=2', *test_args], check=True)
