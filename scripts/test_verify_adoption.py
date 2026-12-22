"""Exercise release-evidence failure handling without running Go or CTS."""
import importlib.util
import json
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch

SPEC = importlib.util.spec_from_file_location('verify_adoption', Path(__file__).with_name('verify-adoption.py'))
VERIFY = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(VERIFY)


class EvidenceTests(unittest.TestCase):
    def test_canonical_expectations_require_exact_historical_headers(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            fixture = root / 'suite.json'
            def project(tests):
                fixture.write_text(json.dumps({'tests': tests}))
                spec = {'meta': {'snapshot_id': 'test'}, 'suites': [{'file': fixture.name}]}
                return VERIFY.canonical_aes_manifest(root / 'manifest.json', spec, root)

            case = {'id': 'aes-header-address-collision-document',
                    'expected': {'result': {'events': [{'header': '$.["aeon:version"]'}]}}}
            with patch.object(VERIFY, 'CANONICAL_HEADERS', {case['id']: ('version',)}):
                path = project([case])
                self.assertEqual(json.loads(fixture.read_text())['tests'], [case])
                derived = json.loads((path.parent / fixture.name).read_text())
                self.assertEqual(derived['tests'][0]['expected']['result']['events'][0]['header'], '$.version')
                for cases in ([], [case, case], [dict(case, id='unknown')], [dict(case, expected={})]):
                    with self.assertRaises(RuntimeError):
                        project(cases)

    def test_native_cts_must_execute_complete_suite(self):
        def events(action, summary=''):
            return '\n'.join(json.dumps(e) for e in [
                {'Test': 'TestAeosAllCTSSuites', 'Action': action},
                {'Test': 'TestAeosAllCTSSuites', 'Action': 'output', 'Output': summary}])
        VERIFY.verify_native_cts(events('pass', 'Aeos CTS summary: 154/154 test cases passed across all suites'))
        for output in ['', events('skip'), events('pass', 'Aeos CTS summary: 153/154 test cases passed')]:
            with self.subTest(output=output), self.assertRaises(RuntimeError):
                VERIFY.verify_native_cts(output)

    def exercise(self, failure=None, mutate=False):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            source = root / 'go.mod'
            source.write_text('module example.test/check\ngo 1.23\n')
            output = root / 'evidence'
            output.mkdir()
            (output / 'passed.json').write_text('{"pass":true}')
            calls = []

            def run(command, **kwargs):
                calls.append(command)
                stdout = ''
                if command == ['go', 'version']:
                    stdout = 'go version go1.27.1 darwin/arm64\n'
                elif command[:2] == ['go', 'env']:
                    stdout = json.dumps(dict(GOOS='darwin', GOARCH='arm64', GOVERSION='go1.27.1'))
                if mutate and command[:2] == ['go', 'build']:
                    source.write_text(source.read_text() + '// concurrent edit\n')
                return subprocess.CompletedProcess(command, 1 if failure and command[:2] == failure else 0,
                                                   stdout, 'controlled failure' if failure and command[:2] == failure else '')

            args = ['verify-adoption.py', '--cross-build-only', '--output', str(output)]
            with patch.object(VERIFY, 'ROOT', root), patch.object(sys, 'argv', args), patch.object(VERIFY.subprocess, 'run', side_effect=run):
                if failure or mutate:
                    with self.assertRaises(RuntimeError):
                        VERIFY.main()
                else:
                    VERIFY.main()
            return ({p.name: p.read_text() for p in output.iterdir() if p.is_file()}, calls)

    def test_success_binds_six_cross_builds_to_unchanged_source(self):
        files, calls = self.exercise()
        self.assertEqual(files['source-manifest.json'], files['source-after.json'])
        self.assertEqual(json.loads(files['passed.json'])['scope'], 'cross-build only')
        records = json.loads(files['commands.json'])
        builds = [r for r in records if r['name'].startswith('build-')]
        self.assertEqual(len(builds), 6)
        self.assertEqual({(r['target_environment']['GOOS'], r['target_environment']['GOARCH']) for r in builds},
                         {(s, a) for s in ['darwin', 'linux', 'windows'] for a in ['amd64', 'arm64']})
        self.assertTrue(all(r['returncode'] == 0 for r in records))

    def test_failed_build_removes_stale_success_and_preserves_failure(self):
        files, calls = self.exercise(failure=['go', 'build'])
        self.assertNotIn('passed.json', files)
        self.assertEqual(json.loads(files['commands.json'])[-1]['returncode'], 1)
        self.assertEqual(files['build-darwin-amd64.stderr'], 'controlled failure')
        self.assertEqual(sum(c[:2] == ['go', 'build'] for c in calls), 1)

    def test_concurrent_source_change_stops_even_successful_command(self):
        files, calls = self.exercise(mutate=True)
        self.assertNotIn('passed.json', files)
        self.assertNotEqual(files['source-manifest.json'], files['source-after.json'])
        self.assertEqual(sum(c[:2] == ['go', 'build'] for c in calls), 1)


if __name__ == '__main__':
    unittest.main()
