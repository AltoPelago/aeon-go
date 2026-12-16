#!/usr/bin/env python3
"""Serial, fail-closed adoption verification. Requires Python 3 and Node >=18.
The benchmark-host cost gates are separate; hosted timing is not a substitute.
"""
import argparse
import hashlib
import json
import os
from pathlib import Path
import platform
import subprocess
import sys

ROOT = Path(__file__).resolve().parents[1]
CTS_REVISION = '9be97779da31eea9d5c7263f25de9f1671d75e95'
TOOLING_REVISION = 'cb0127d96462308acc38eb73140bee67f64ad8c7'


def verify_native_cts(output):
    events = [json.loads(line) for line in output.splitlines() if line.startswith('{')]
    suite = [e for e in events if e.get('Test') == 'TestAeosAllCTSSuites']
    if not any(e.get('Action') == 'pass' for e in suite) or any(e.get('Action') == 'skip' for e in suite):
        raise RuntimeError('native AEOS CTS suite did not execute successfully')
    if not any('Aeos CTS summary: 154/154 test cases passed' in e.get('Output', '') for e in suite):
        raise RuntimeError('unexpected native AEOS CTS case count')


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--cts', type=Path)
    parser.add_argument('--tooling', type=Path)
    parser.add_argument('--output', type=Path, required=True)
    parser.add_argument('--cross-build-only', action='store_true')
    parser.add_argument('--expected-goos')
    parser.add_argument('--expected-goarch')
    parser.add_argument('--expected-go-version')
    args = parser.parse_args()
    output = args.output.resolve()
    output.mkdir(parents=True, exist_ok=True)
    # Never leave a previous success marker after a failed verification.
    (output / 'passed.json').unlink(missing_ok=True)
    env = dict(os.environ, GOBIN=str(output / 'bin'), GOTOOLCHAIN='local')
    def source_snapshot():
        files = [p for base in ['cmd', 'internal', 'scripts', 'docs', '.github']
                 for p in (ROOT / base).rglob('*') if p.is_file() and '__pycache__' not in p.parts]
        files += [ROOT / name for name in ['go.mod', 'README.md', 'CHANGELOG.md'] if (ROOT / name).is_file()]
        return {str(p.relative_to(ROOT)): hashlib.sha256(p.read_bytes()).hexdigest() for p in sorted(files)}
    initial_source = source_snapshot()
    (output / 'source-manifest.json').write_text(json.dumps(initial_source, indent=2) + '\n')
    commands = []

    def run(name, command, extra=None, data=None, check=True):
        record = {'name': name, 'argv': command, 'target_environment': extra or {}}
        commands.append(record)
        (output / 'commands.json').write_text(json.dumps(commands, indent=2) + '\n')
        result = subprocess.run(command, cwd=ROOT, env=dict(env, **(extra or {})),
                                input=data, text=True, encoding='utf-8', capture_output=True)
        (output / (name + '.stdout')).write_text(result.stdout, encoding='utf-8')
        (output / (name + '.stderr')).write_text(result.stderr, encoding='utf-8')
        record['returncode'] = result.returncode
        (output / 'commands.json').write_text(json.dumps(commands, indent=2) + '\n')
        current_source = source_snapshot()
        (output / 'source-after.json').write_text(json.dumps(current_source, indent=2) + '\n')
        if current_source != initial_source:
            raise RuntimeError('source changed during ' + name)
        if check and result.returncode:
            raise RuntimeError('%s failed (%s); see %s' % (name, result.returncode, output))
        return result.stdout

    metadata = {'go': run('go-version', ['go', 'version']).strip(),
                'platform': platform.platform(), 'machine': platform.machine(),
                'scope': 'cross-build only' if args.cross_build_only else 'native execution'}
    toolchain = json.loads(run('go-environment', ['go', 'env', '-json', 'GOOS', 'GOARCH', 'GOVERSION']))
    metadata['toolchain'] = toolchain
    for key, expected in [('GOOS', args.expected_goos), ('GOARCH', args.expected_goarch), ('GOVERSION', args.expected_go_version)]:
        if expected and toolchain[key] != expected:
            raise RuntimeError('unexpected %s: %s, expected %s' % (key, toolchain[key], expected))
    (output / 'environment.json').write_text(json.dumps(metadata, indent=2) + '\n')
    if args.cross_build_only:
        for system in ['darwin', 'linux', 'windows']:
            for arch in ['amd64', 'arm64']:
                run('build-' + system + '-' + arch,
                    ['go', 'build', '-p', '1', './cmd/aeon', './cmd/aeon-cts'],
                    {'CGO_ENABLED': '0', 'GOOS': system, 'GOARCH': arch})
    else:
        if args.cts is None or args.tooling is None:
            parser.error('--cts and --tooling are required for native verification')
        for repo, revision in [(args.cts, CTS_REVISION), (args.tooling, TOOLING_REVISION)]:
            repo = repo.resolve()
            actual = subprocess.check_output(['git', '-C', str(repo), 'rev-parse', 'HEAD'], text=True).strip()
            if actual != revision:
                raise RuntimeError('unexpected authority revision: ' + str(repo))
            if subprocess.check_output(['git', '-C', str(repo), 'status', '--porcelain', '--untracked-files=no'], text=True):
                raise RuntimeError('modified authority checkout: ' + str(repo))
        env['AEON_CTS_ROOT'] = str(args.cts.resolve())
        native_output = run('native', ['go', 'test', '-p', '1', '-count=1', '-json', './internal/...', './cmd/...'])
        verify_native_cts(native_output)
        run('vet', ['go', 'vet', '-p', '1', './internal/...', './cmd/...'])
        run('race', ['go', 'test', '-p', '1', '-count=1', '-race', './internal/core', './internal/format', './internal/aeos', './cmd/aeon', './cmd/aeon-cts'])
        run('install', ['go', 'install', '-p', '1', './cmd/aeon', './cmd/aeon-cts'])
        suffix = '.exe' if os.name == 'nt' else ''
        artifacts = {}
        for name in ['aeon', 'aeon-cts']:
            binary = output / 'bin' / (name + suffix)
            artifacts[binary.name] = hashlib.sha256(binary.read_bytes()).hexdigest()
            run('build-info-' + name, ['go', 'version', '-m', str(binary)])
        (output / 'artifact-manifest.json').write_text(json.dumps(artifacts, indent=2) + '\n')
        source = output / 'smoke.aeon'
        source.write_text('source={name="v"}\nclone=~source.name\npointer=~>source.name\n', encoding='utf-8')
        result = json.loads(run('installed-source', [str(output / 'bin' / ('aeon' + suffix)), 'inspect', str(source), '--json']))
        if [e['path'] for e in result['events']] != ['$.source', '$.source.name', '$.clone', '$.pointer'] or result['errors']:
            raise RuntimeError('installed source projection differs')
        envelope = {'lane': 'core', 'fixture': {'source': source.read_text(encoding='utf-8')}}
        protocol = json.loads(run('installed-protocol', [str(output / 'bin' / ('aeon-cts' + suffix))], data=json.dumps(envelope)))
        if not protocol['ok'] or [b['path'] for b in protocol['result']['bindings']] != [e['path'] for e in result['events']]:
            raise RuntimeError('installed protocol projection differs')
        cts_root = args.cts.resolve() / 'cts'
        failures = []
        for lane, expected_cases in [('core', 725), ('aes', 104)]:
            manifest = cts_root / lane / 'v1' / (lane + '-cts.v1.snapshot-0.7.json')
            spec = json.loads(manifest.read_text(encoding='utf-8'))
            for suite in spec['suites']:
                if hashlib.sha256((manifest.parent / suite['file']).read_bytes()).hexdigest() != suite['content_sha256']:
                    raise RuntimeError('CTS content digest mismatch in ' + str(manifest) + ': ' + suite['file'])
            name = lane + '-0.7'
            cts_output = run(name, ['node', str(args.tooling.resolve() / 'scripts/cts-source-lane-runner.mjs'),
                                   '--sut', str(output / 'bin' / ('aeon' + suffix)),
                                   '--cts', str(manifest), '--lane', lane],
                             {'AEONITE_CTS_ROOT': str(cts_root)}, check=False)
            if commands[-1]['returncode'] or f'Summary: pass={expected_cases} fail=0' not in cts_output.splitlines():
                failures.append(name)
        if failures:
            raise RuntimeError('CTS qualification failed for ' + ', '.join(failures) + '; see ' + str(output))
    if source_snapshot() != initial_source:
        raise RuntimeError('source changed during verification')
    (output / 'passed.json').write_text(json.dumps({'pass': True, **metadata}, indent=2) + '\n')


if __name__ == '__main__':
    try:
        main()
    except Exception as error:
        print(str(error), file=sys.stderr)
        sys.exit(1)
