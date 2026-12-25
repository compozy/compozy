#!/usr/bin/env python3
"""Run one independent frontend lane using the selected workspace closure."""
import json
import os
import shutil
import tempfile
import subprocess
import sys
from pathlib import Path

lane = sys.argv[1]
receipt_manifest = Path('.turbo/ci-receipts.json')
receipt_manifest.parent.mkdir(exist_ok=True)
receipt_manifest.write_text('[]')
current_receipts = []
selected = json.loads(os.environ['CI_WORKSPACES'])
all_packages = '*' in selected
site_sdk = {'@compozy/site', '@compozy/client', '@compozy/extension-sdk', '@compozy/extension-react', '@compozy/example-prompt-enhancer', '@compozy/view-program-fixture'}
packages = json.load(open('package.json'))['workspaces']
names = [json.load(open(path + '/package.json'))['name'] for path in packages]
names = [name for name in names if name != '@compozy/desktop'
         and (all_packages or name in selected)
         and ((name in site_sdk) == (lane == 'site-sdk'))]


def run(*args):
    """Run a required command and propagate failure."""
    subprocess.run(args, check=True)


def changed_proto_paths():
    """Filter problems only for changes confined to prototypes, drafts, or flows."""
    if os.environ.get('GITHUB_EVENT_NAME') != 'pull_request':
        return None
    try:
        proc = subprocess.run(
            ['git', 'diff', '--name-only', '--no-renames', '-z', 'HEAD^1', 'HEAD', '--',
             'web/', 'packages/', 'sdk/', 'bun.lock', 'package.json', 'scripts/ci-frontend.py'],
            check=True, capture_output=True, text=True,
        )
    except subprocess.CalledProcessError:
        return None
    if proc is None or proc.stdout is None:
        return []
    paths = [path for path in proc.stdout.split('\0') if path]
    # Production modules can break any importing prototype. Keep every diagnostic.
    if any(not (path.startswith(('web/src/drafts/', 'web/flows/')) or
                (path.startswith('web/src/') and path.endswith('.proto.tsx'))) for path in paths):
        return None
    return [path.removeprefix('web/') for path in paths]


def parse_proto_json(args):
    proc = subprocess.run(args, capture_output=True, text=True)
    if proc is None or proc.stdout is None:
        return 0, {}
    for line in reversed(proc.stdout.splitlines()):
        stripped = line.strip()
        if stripped.startswith('{'):
            return proc.returncode, json.loads(stripped)
    if proc.stdout:
        sys.stdout.write(proc.stdout)
    if proc.stderr:
        sys.stderr.write(proc.stderr)
    raise RuntimeError(f'Command {args} produced no JSON output (exit {proc.returncode})')


def verify_protos():
    changed = changed_proto_paths()
    if changed == []:
        return
    slugs = set()
    # The coverage rule below is only for drafts, so component prototypes have their own set.
    component_slugs = set()
    flows = set()
    files = set(changed or ())
    for rel in files:
        parts = Path(rel).parts
        if len(parts) >= 3 and parts[0] == 'src' and parts[1] == 'drafts':
            slugs.add(parts[2])
        elif len(parts) >= 2 and parts[0] == 'flows' and rel.endswith('.flow.ts'):
            flows.add(Path(rel).name.removesuffix('.flow.ts'))
        elif rel.endswith('.proto.tsx'):
            name = parts[-1].removesuffix('.proto.tsx')
            component_slugs.add(parts[-2] if name == 'index' else name)

    code, report = parse_proto_json(['bun', 'run', 'proto', 'check', '--json'])
    if report.get('error'):
        print(json.dumps({'error': report.get('error')}, indent=2), file=sys.stderr)
        raise SystemExit(1)
    problems = report.get('problems', [])
    if changed is not None:
        problems = [
            p for p in problems
            if p.get('file') in files or p.get('slug') in slugs | component_slugs or p.get('flow') in flows
            # A failed compilation stops every prototype and names none of them.
            or not (p.get('file') or p.get('slug') or p.get('flow'))
        ]
    if problems or (changed is None and code != 0):
        print(json.dumps({'problems': problems}, indent=2), file=sys.stderr)
        raise SystemExit(1)

    cov_code, coverage = parse_proto_json(['bun', 'run', 'proto', 'flow', 'coverage', '--json'])
    uncovered = coverage.get('uncovered', [])
    if changed is not None:
        # Only fail uncovered states on changed drafts when a flow covers that spec/slug.
        uncovered = [item for item in uncovered if item.get('proto') in slugs]
        if flows and uncovered:
            print(json.dumps({'uncovered': uncovered}, indent=2), file=sys.stderr)
            raise SystemExit(1)
    elif cov_code != 0 and uncovered:
        print(json.dumps({'uncovered': uncovered}, indent=2), file=sys.stderr)
        raise SystemExit(1)


def turbo(tasks, targets, test_args=()):
    """Require a fresh receipt from every selected Turbo invocation."""
    if targets:
        before = set(Path('.turbo/runs').glob('*.json'))
        run('bunx', '--no-install', 'turbo', 'run', *tasks,
            *['--filter=' + name for name in targets],
            '--concurrency=2', '--log-order=stream', '--summarize',
            *(['--', *test_args] if test_args else []))
        receipts = set(Path('.turbo/runs').glob('*.json')) - before
        if len(receipts) != 1:
            raise RuntimeError(f'Expected one new Turbo receipt for {tasks}: got {len(receipts)}')
        current_receipts.extend(str(path) for path in sorted(receipts))
        receipt_manifest.write_text(json.dumps(current_receipts))

if lane == 'lint':
    run('bun', 'run', 'lint')
elif lane == 'web-tests':
        # Build a standalone copy, without a monorepo tsconfig or workspace dependency.
        with tempfile.TemporaryDirectory() as tmp:
            example = Path(tmp) / 'prompt-enhancer'
            shutil.copytree('sdk/examples/prompt-enhancer', example,
                            ignore=shutil.ignore_patterns('node_modules', 'dist'))
            run('npm', 'pack', './sdk/typescript', '--pack-destination', tmp)
            bundle, = Path(tmp).glob('*.tgz')
            path = example / 'package.json'
            manifest = json.loads(path.read_text())
            manifest['dependencies']['@compozy/extension-sdk'] = 'file:' + str(bundle)
            path.write_text(json.dumps(manifest))
            run('bun', 'install', '--ignore-scripts', '--cwd', str(example))
            run('bun', 'run', '--cwd', str(example), 'build')
    if 'compozy-web' in names:
        turbo(['test'], ['compozy-web'],
              ['--shard=' + os.environ['CI_WEB_SHARD'], '--maxWorkers=75%'])
else:
    turbo(['typecheck', 'test'], [name for name in names if name != 'compozy-web'])
    turbo(['typecheck'], [name for name in names if name == 'compozy-web'])
    turbo(['build'], [name for name in names if name in {'compozy-web', '@compozy/site', '@compozy/brand', '@compozy/example-prompt-enhancer'}])
    if '@compozy/client' in names:
        turbo(['test:package'], ['@compozy/client'])
    if lane == 'site-sdk' and (all_packages or any(name.startswith('@compozy/') for name in selected)):
        for package in ['sdk/typescript', 'sdk/react', 'sdk/client']:
            run('scripts/publish-sdk-package.sh', '--dry-run', package, '0.0.0-beta.0', 'beta')
        # Build a standalone copy, without a monorepo tsconfig or workspace dependency.
        with tempfile.TemporaryDirectory() as tmp:
            example = Path(tmp) / 'prompt-enhancer'
            shutil.copytree('sdk/examples/prompt-enhancer', example,
                            ignore=shutil.ignore_patterns('node_modules', 'dist'))
            run('npm', 'pack', './sdk/typescript', '--pack-destination', tmp)
            bundle, = Path(tmp).glob('*.tgz')
            path = example / 'package.json'
            manifest = json.loads(path.read_text())
            manifest['dependencies']['@compozy/extension-sdk'] = 'file:' + str(bundle)
            path.write_text(json.dumps(manifest))
            run('bun', 'install', '--ignore-scripts', '--cwd', str(example))
            run('bun', 'run', '--cwd', str(example), 'build')
    if 'compozy-web' in names:
        run('bun', 'scripts/bench-session-retention.mjs',
            'web/src/systems/session/lib/session-thread-repository.ts', '4000', '1', '16777216')
        verify_protos()
