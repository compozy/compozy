"""Check selection and execution of the web cold audit with shard receipts."""

import json
import os
import runpy
from unittest.mock import patch


def check_web_shard_receipt(root, report, receipt):
    output = root / 'shard-report-output'
    tasks = json.loads(receipt.read_text())['tasks']
    for status, hit in [('MISS', 'false'), ('HIT', 'true')]:
        tasks[0]['cache']['status'] = status
        receipt.write_text(json.dumps({'tasks': tasks}))
        output.write_text('')
        with patch.dict(os.environ, GITHUB_OUTPUT=str(output)), patch('subprocess.run') as audit:
            runpy.run_path(report)
        audit.assert_not_called()
        assert output.read_text() == f'web_test_cache_hit={hit}\n'
        assert (root / 'web-shard-receipt.json').read_bytes() == receipt.read_bytes()


def check_web_shard_audit(root, report, web_lanes):
    # abc123 samples shard 3. The planner sees all lane receipts before choosing.
    for event, forced, hits, selected in [
        ('push', '', {1, 2, 3, 4}, '3/4'),
        ('schedule', '', {1, 2, 4}, '4/4'),
        ('push', '', {2}, '2/4'),
        ('push', '', set(), None),
        ('pull_request', '', {3}, None),
        ('pull_request', '1', {1}, '1/4'),
    ]:
        for lane in web_lanes:
            if lane['lane'] != 'web-tests':
                continue
            index = lane['shard_index']
            receipt = root / f'turbo-receipts-web-tests-{index}' / 'web-shard-receipt.json'
            tasks = json.loads(receipt.read_text())['tasks']
            tasks[0]['cache']['status'] = 'HIT' if index in hits else 'MISS'
            receipt.write_text(json.dumps({'tasks': tasks}))
        output = root / 'selected-shard'
        output.write_text('')
        with patch.dict(os.environ, GITHUB_EVENT_NAME=event, CI_TURBO_COLD_AUDIT=forced, GITHUB_OUTPUT=str(output),
                        CI_FRONTEND_LANES=json.dumps(web_lanes[::-1]), GITHUB_SHA='abc123'), \
                patch('sys.argv', [report, '--select-web-shard', str(root)]), patch('subprocess.run') as audit:
            runpy.run_path(report)
        assert output.read_text() == f'shard={selected or ""}\n'
        audit.assert_not_called()
        if selected:
            with patch('sys.argv', [report, '--audit-web-shard', selected]), patch('subprocess.run') as audit:
                runpy.run_path(report)
            audit.assert_called_once_with(['bunx', '--no-install', 'turbo', 'run', 'test',
                '--filter=compozy-web', '--cache=', '--concurrency=2',
                '--', '--shard=' + selected, '--maxWorkers=75%'], check=True)
    with patch.dict(os.environ, GITHUB_EVENT_NAME='push', CI_FRONTEND_LANES=json.dumps(web_lanes)), \
            patch('sys.argv', [report, '--select-web-shard', str(root / 'missing')]):
        try:
            runpy.run_path(report)
            raise AssertionError('missing web shard receipt was accepted')
        except RuntimeError as error:
            assert 'Missing Turbo receipt for web shard 1/4' in str(error)
