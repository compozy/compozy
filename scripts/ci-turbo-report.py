#!/usr/bin/env python3
"""Report Turbo receipts and audit one deterministic cached test task cold."""
import hashlib
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys


def read_tasks(files):
    if not files:
        raise RuntimeError('No Turbo receipts recorded for this frontend lane')
    return [task for file in files for task in json.loads(file.read_text()).get('tasks', [])]


def cache_hits(tasks):
    return [task for task in tasks if task.get('cache', {}).get('status') == 'HIT']


def cached_tests(hits):
    return {task['package'] for task in hits if task.get('task') == 'test'}


def write_output(name, value):
    if path := os.environ.get('GITHUB_OUTPUT'):
        with open(path, 'a') as output:
            output.write(f'{name}={value}\n')


def report_receipts(tasks, hits):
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


def audit_enabled():
    if os.environ.get('GITHUB_EVENT_NAME') == 'pull_request' and os.environ.get('CI_TURBO_COLD_AUDIT') != '1':
        print('Cold cache audit: skipped on pull_request (audited on main and scheduled runs).')
        return False
    return True


def commit_sample(package):
    seed = os.environ.get('GITHUB_SHA', '')
    return int(hashlib.sha256((seed + package).encode()).hexdigest(), 16)


def audit(package, *test_args):
    print(f'Cold cache audit: {package}#test {" ".join(test_args)}'.rstrip(), flush=True)
    subprocess.run(['bunx', '--no-install', 'turbo', 'run', 'test', '--filter=' + package,
                    '--cache=', '--concurrency=2', *(['--', *test_args] if test_args else [])], check=True)


def select_web_shard(artifact_root):
    package = 'compozy-web'
    lanes = json.loads(os.environ['CI_FRONTEND_LANES'])
    shards = sorted((lane for lane in lanes if lane['lane'] == 'web-tests'),
                    key=lambda lane: lane['shard_index'])
    hits = []
    for lane in shards:
        artifact = artifact_root / f"turbo-receipts-web-tests-{lane['shard_index']}"
        receipt = artifact / 'web-shard-receipt.json'
        if not receipt.is_file():
            raise RuntimeError(f"Missing Turbo receipt for web shard {lane['shard']}")
        if package in cached_tests(cache_hits(read_tasks([receipt]))):
            hits.append(lane['shard'])

    if not hits:
        print('Cold cache audit: no cached web test shard.')
        return ''
    sample = commit_sample(package)
    preferred = shards[sample % len(shards)]['shard']
    return preferred if preferred in hits else hits[sample % len(hits)]


def report_lane():
    files = [Path(path) for path in json.loads(Path('.turbo/ci-receipts.json').read_text())]
    tasks = read_tasks(files)
    hits = cache_hits(tasks)
    report_receipts(tasks, hits)
    shard = os.environ.get('CI_WEB_SHARD')
    if shard:
        if len(files) != 1:
            raise RuntimeError(f'Expected one Turbo receipt for web shard {shard}: got {len(files)}')
        shutil.copyfile(files[0], 'web-shard-receipt.json')
        hit = 'compozy-web' in cached_tests(hits)
        write_output('web_test_cache_hit', 'true' if hit else 'false')
        return
    candidates = cached_tests(hits)
    if not candidates:
        print('Cold cache audit: no cached test task in this lane.')
    elif audit_enabled():
        audit(min(candidates, key=commit_sample))


if len(sys.argv) == 3 and sys.argv[1] == '--select-web-shard':
    selected = select_web_shard(Path(sys.argv[2])) if audit_enabled() else ''
    write_output('shard', selected)
elif len(sys.argv) == 3 and sys.argv[1] == '--audit-web-shard':
    audit('compozy-web', '--shard=' + sys.argv[2], '--maxWorkers=75%')
else:
    report_lane()
