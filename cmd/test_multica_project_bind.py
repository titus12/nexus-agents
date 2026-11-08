"""Offline contract tests: never use live credentials or send notifications."""
import importlib.util
import json
from pathlib import Path
import shutil
import unittest
from uuid import uuid4


SCRIPT = Path(__file__).resolve().parents[1] / 'skills/multica-project-bind/scripts/bind_project.py'
spec = importlib.util.spec_from_file_location('project_bind', SCRIPT)
m = importlib.util.module_from_spec(spec)
spec.loader.exec_module(m)
SESSION = '11111111-1111-4111-8111-111111111111'
AGENT = '22222222-2222-4222-8222-222222222222'
PROJECT = '33333333-3333-4333-8333-333333333333'
OTHER = '44444444-4444-4444-8444-444444444444'
WORKSPACE = '55555555-5555-4555-8555-555555555555'
CONTEXT = dict(session=SESSION, agent=AGENT)


class FakeAPI:
    def __init__(self):
        self.project_id = None
        self.projects = [dict(id=PROJECT, title='Example')]
        self.resources = [dict(resource_type='local_directory', resource_ref=dict(local_path='D:/projects/example'))]
        self.calls = []
        self.patch_mode = None
        self.session_reads = 0
        self.route = True
        self.race = False

    def call(self, method, path, body=None):
        self.calls.append((method, path, body))
        if method == 'PATCH':
            if self.patch_mode != 'rejected':
                self.project_id = body['project_id']
            if self.patch_mode in ('timeout_applied', 'rejected', 'readback_fails'):
                raise m.Failure('api_unavailable', 'Simulated failure')
            if self.patch_mode == 'conflict':
                self.project_id = OTHER
            return {}
        if path.startswith('/api/chat/sessions/'):
            self.session_reads += 1
            if self.session_reads >= 3 and self.patch_mode == 'readback_fails':
                raise m.Failure('api_unavailable', 'Readback unavailable')
            if self.session_reads == 2 and self.race:
                self.project_id = OTHER
            return dict(id=SESSION, agent_id=AGENT, project_id=self.project_id, is_current_channel_route=self.route)
        if path == '/api/projects':
            return self.projects
        if path.endswith('/resources'):
            return self.resources
        if path == '/api/projects/' + PROJECT:
            return self.projects[0]
        raise AssertionError((method, path))


class ProjectBindingTests(unittest.TestCase):
    def bind(self, api, **kwargs):
        return m.bind(api, CONTEXT, 'Example', accessible=lambda _: True, **kwargs)

    def test_success_only_patches_current_session(self):
        api = FakeAPI()
        result = self.bind(api)
        self.assertEqual(result['code'], 'bound')
        self.assertTrue(result['next_turn_required'])
        writes = [c for c in api.calls if c[0] == 'PATCH']
        self.assertEqual(writes, [('PATCH', '/api/chat/sessions/' + SESSION, {'project_id': PROJECT})])

    def test_bound_topic_never_switches_even_when_other_project_requested(self):
        api = FakeAPI()
        api.project_id = OTHER
        self.assertEqual(self.bind(api)['project_id'], OTHER)
        self.assertEqual(len(api.calls), 1)

    def test_status_never_resolves_or_writes(self):
        api = FakeAPI()
        self.assertEqual(self.bind(api, status=True)['code'], 'current_binding')
        self.assertEqual(len(api.calls), 1)

    def test_duplicate_name_requires_selection(self):
        api = FakeAPI()
        api.projects.append(dict(id=OTHER, title='Example'))
        with self.assertRaises(m.Failure) as error:
            self.bind(api)
        self.assertEqual(error.exception.payload['code'], 'ambiguous_project')
        self.assertFalse(any(c[0] == 'PATCH' for c in api.calls))

    def test_no_fuzzy_name_matching(self):
        api = FakeAPI()
        with self.assertRaises(m.Failure):
            m.bind(api, CONTEXT, 'Exam', accessible=lambda _: True)

    def test_directory_access_required(self):
        api = FakeAPI()
        with self.assertRaises(m.Failure) as error:
            m.bind(api, CONTEXT, 'Example', accessible=lambda _: False)
        self.assertEqual(error.exception.payload['code'], 'directory_unavailable')
        self.assertFalse(any(c[0] == 'PATCH' for c in api.calls))

    def test_multiple_local_resources_not_silently_chosen(self):
        api = FakeAPI()
        api.resources *= 2
        with self.assertRaises(m.Failure) as error:
            self.bind(api)
        self.assertEqual(error.exception.payload['code'], 'ambiguous_directory')

    def test_id_and_registered_path_selection(self):
        api = FakeAPI()
        self.assertEqual(m.bind(api, CONTEXT, PROJECT, by='id', accessible=lambda _: True)['project_id'], PROJECT)
        api = FakeAPI()
        self.assertEqual(m.bind(api, CONTEXT, 'd:\\projects\\example', by='path', accessible=lambda _: True)['project_id'], PROJECT)

    def test_new_binding_during_resolution_is_preserved(self):
        api = FakeAPI()
        api.race = True
        self.assertEqual(self.bind(api)['code'], 'already_bound')
        self.assertFalse(any(c[0] == 'PATCH' for c in api.calls))

    def test_timeout_readback_recovers_without_duplicate_write(self):
        api = FakeAPI()
        api.patch_mode = 'timeout_applied'
        self.assertTrue(self.bind(api)['recovered_after_write_error'])
        self.assertEqual(sum(c[0] == 'PATCH' for c in api.calls), 1)

    def test_rejected_write_not_reported_as_bound(self):
        api = FakeAPI()
        api.patch_mode = 'rejected'
        with self.assertRaises(m.Failure):
            self.bind(api)

    def test_readback_unavailable_is_uncertain(self):
        api = FakeAPI()
        api.patch_mode = 'readback_fails'
        with self.assertRaises(m.Failure) as error:
            self.bind(api)
        self.assertEqual(error.exception.payload['code'], 'binding_uncertain')

    def test_conflict_never_rolls_back_another_binding(self):
        api = FakeAPI()
        api.patch_mode = 'conflict'
        with self.assertRaises(m.Failure) as error:
            self.bind(api)
        self.assertEqual(error.exception.payload['code'], 'binding_conflict')
        self.assertEqual(api.project_id, OTHER)
        self.assertEqual(sum(c[0] == 'PATCH' for c in api.calls), 1)

    def test_stale_topic_cannot_bind(self):
        api = FakeAPI()
        api.route = False
        with self.assertRaises(m.Failure) as error:
            self.bind(api)
        self.assertEqual(error.exception.payload['code'], 'stale_route')
        self.assertEqual(len(api.calls), 1)


class TaskCredentialTests(unittest.TestCase):
    def setUp(self):
        cache = Path(__file__).resolve().parents[1] / '.cache'
        self.cwd = cache / ('project-bind-test-' + uuid4().hex)
        self.cwd.mkdir()
        def cleanup():
            assert self.cwd.resolve().parent == cache.resolve()
            shutil.rmtree(self.cwd)
        self.addCleanup(cleanup)
        (self.cwd / '.multica').mkdir()
        self.marker = self.cwd / '.multica/daemon_task_context.json'
        self.marker.write_text(json.dumps(dict(chat_session_id=SESSION, agent_id=AGENT)), encoding='utf-8')
        self.env = dict(MULTICA_TOKEN='mat_test_only', MULTICA_SERVER_URL='https://example.invalid', MULTICA_WORKSPACE_ID=WORKSPACE)

    def test_task_environment_works(self):
        self.assertEqual(m.task_context(self.env, self.cwd)['session'], SESSION)

    def test_empty_task_config_root_with_environment_credentials(self):
        config = self.cwd / 'empty-private-config'
        config.mkdir()
        self.env['MULTICA_TASK_CONFIG_ROOT'] = str(config)
        self.assertEqual(m.task_context(self.env, self.cwd)['session'], SESSION)

    def test_empty_task_config_root_without_credentials_fails_closed(self):
        config = self.cwd / 'empty-private-config'
        config.mkdir()
        with self.assertRaises(m.Failure) as error:
            m.task_context(dict(MULTICA_TASK_CONFIG_ROOT=str(config)), self.cwd)
        self.assertEqual(error.exception.payload['code'], 'missing_task_token')

    def test_invalid_existing_task_config_is_identified(self):
        config = self.cwd / 'invalid-private-config'
        config.mkdir()
        (config / 'config.json').write_text('{', encoding='utf-8')
        self.env['MULTICA_TASK_CONFIG_ROOT'] = str(config)
        with self.assertRaises(m.Failure) as error:
            m.task_context(self.env, self.cwd)
        self.assertEqual(error.exception.payload['source'], 'task_config')

    def test_missing_task_token_fails_closed(self):
        del self.env['MULTICA_TOKEN']
        with self.assertRaises(m.Failure) as error:
            m.task_context(self.env, self.cwd)
        self.assertEqual(error.exception.payload['code'], 'missing_task_token')

    def test_user_token_is_rejected_without_echo(self):
        self.env['MULTICA_TOKEN'] = 'user-secret-not-a-task-token'
        with self.assertRaises(m.Failure) as error:
            m.task_context(self.env, self.cwd)
        self.assertNotIn(self.env['MULTICA_TOKEN'], json.dumps(error.exception.payload))

    def test_task_config_root_layout(self):
        config = self.cwd / 'private-config'
        config.mkdir()
        (config / 'config.json').write_text(json.dumps(dict(token='mat_test_only', server_url='https://example.invalid', workspace_id=WORKSPACE)), encoding='utf-8')
        result = m.task_context(dict(MULTICA_TASK_CONFIG_ROOT=str(config)), self.cwd)
        self.assertEqual(result['workspace'], WORKSPACE)

    def test_no_marker_does_not_allow_arbitrary_session_env(self):
        self.marker.unlink()
        self.env['MULTICA_CHAT_SESSION_ID'] = SESSION
        with self.assertRaises(m.Failure):
            m.task_context(self.env, self.cwd)

    def test_conflicting_identity_rejected(self):
        self.env['MULTICA_CHAT_SESSION_ID'] = OTHER
        with self.assertRaises(m.Failure):
            m.task_context(self.env, self.cwd)

    def test_remote_plain_http_rejected(self):
        self.env['MULTICA_SERVER_URL'] = 'http://example.invalid'
        with self.assertRaises(m.Failure):
            m.task_context(self.env, self.cwd)

