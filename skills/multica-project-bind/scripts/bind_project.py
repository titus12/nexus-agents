"""Bind only the current MultiCA task's chat to one existing local project."""
from __future__ import annotations

import argparse
import json
import ntpath
import os
from pathlib import Path
import sys
from urllib.error import HTTPError, URLError
from urllib.parse import urlparse
from urllib.request import HTTPRedirectHandler, Request, build_opener
from uuid import UUID


class Failure(Exception):
    def __init__(self, code, message, **details):
        self.payload = dict(ok=False, code=code, message=message, **details)
        super().__init__(message)


def uuid(value, label):
    try:
        return str(UUID(str(value)))
    except (ValueError, TypeError, AttributeError):
        raise Failure('invalid_context', f'Invalid {label}.') from None


def read_json(path, source):
    try:
        return json.loads(path.read_text(encoding='utf-8-sig'))
    except (OSError, ValueError):
        raise Failure('missing_task_context', 'Cannot read current task context/config.', source=source) from None


def task_context(env, cwd):
    marker = read_json(cwd / '.multica' / 'daemon_task_context.json', 'task_marker')
    if not isinstance(marker, dict):
        raise Failure('invalid_context', 'Invalid task marker.')
    session = uuid(marker.get('chat_session_id'), 'chat_session_id')
    agent = uuid(marker.get('agent_id'), 'agent_id')
    supplied = env.get('MULTICA_CHAT_SESSION_ID')
    if supplied and uuid(supplied, 'chat_session_id') != session:
        raise Failure('invalid_context', 'Conflicting session identity.')
    config = {}
    root = env.get('MULTICA_TASK_CONFIG_ROOT')
    if root:
        path = Path(root)
        if not path.is_absolute() or path.resolve() == Path.home().joinpath('.multica').resolve():
            raise Failure('invalid_context', 'Expected a private task config directory.')
        # The daemon may create an empty private root and supply credentials
        # entirely through MULTICA_* env vars. Its config file is optional.
        config_path = path / 'config.json'
        if config_path.exists():
            config = read_json(config_path, 'task_config')
        if not isinstance(config, dict):
            raise Failure('invalid_context', 'Invalid task config.')
    token = env.get('MULTICA_TOKEN') or config.get('token', '')
    if not isinstance(token, str) or not token.startswith('mat_'):
        raise Failure('missing_task_token', 'A current mat_ task token is required; no global credential fallback.')
    server = env.get('MULTICA_SERVER_URL') or config.get('server_url', '')
    workspace = uuid(env.get('MULTICA_WORKSPACE_ID') or config.get('workspace_id'), 'workspace_id')
    parsed = urlparse(server)
    local_http = parsed.scheme == 'http' and parsed.hostname in ('localhost', '127.0.0.1', '::1')
    if not server or (parsed.scheme != 'https' and not local_http) or not parsed.hostname or parsed.username or parsed.password or parsed.query or parsed.fragment:
        raise Failure('invalid_context', 'Expected an HTTPS MultiCA URL or loopback HTTP.')
    return dict(session=session, agent=agent, server=server.rstrip('/'), workspace=workspace, token=token)


class NoRedirect(HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        return None


class API:
    def __init__(self, context):
        self.context = context
        self.opener = build_opener(NoRedirect())

    def call(self, method, path, body=None):
        data = None if body is None else json.dumps(body).encode('utf-8')
        req = Request(self.context['server'] + path, data=data, method=method, headers={
            'Authorization': 'Bearer ' + self.context['token'],
            'X-Workspace-ID': self.context['workspace'], 'Content-Type': 'application/json',
        })
        try:
            with self.opener.open(req, timeout=20) as response:
                return json.load(response)
        except HTTPError as error:
            # Never echo remote error bodies, request headers or credentials.
            raise Failure('api_error', 'MultiCA request rejected.', http_status=error.code) from None
        except (URLError, TimeoutError, OSError, ValueError):
            raise Failure('api_unavailable', 'MultiCA request failed or returned invalid JSON.') from None


def rows(data, key):
    if isinstance(data, list):
        return data
    if isinstance(data, dict) and not data.get('has_more'):
        value = data.get(key, data.get('items'))
        if isinstance(value, list):
            return value
    raise Failure('incomplete_response', 'Cannot safely resolve an incomplete project/resource list.')


def local_resources(api, project):
    return [r for r in rows(api.call('GET', '/api/projects/' + uuid(project['id'], 'project_id') + '/resources'), 'resources')
            if r.get('resource_type') == 'local_directory' and isinstance(r.get('resource_ref'), dict)]


def path_key(value):
    return ntpath.normcase(ntpath.normpath(value))


def resolve_project(api, selector, by):
    if by == 'id':
        project = api.call('GET', '/api/projects/' + uuid(selector, 'project_id'))
        return project
    projects = rows(api.call('GET', '/api/projects'), 'projects')
    if by == 'path':
        if not ntpath.isabs(selector):
            raise Failure('invalid_project', 'Use an absolute registered local project path.')
        matches = [p for p in projects if any(path_key(r['resource_ref'].get('local_path', '')) == path_key(selector) for r in local_resources(api, p))]
    else:
        matches = [p for p in projects if p.get('title') == selector]
    if not matches:
        raise Failure('project_not_found', 'No exact registered project matches this selection.')
    if len(matches) > 1:
        raise Failure('ambiguous_project', 'Choose a project ID.', candidates=[dict(id=p['id'], name=p.get('title')) for p in matches])
    return matches[0]


def check_session(api, context):
    session = api.call('GET', '/api/chat/sessions/' + context['session'])
    if session.get('id') != context['session'] or session.get('agent_id') != context['agent']:
        raise Failure('invalid_context', 'Session identity does not match this task.')
    if session.get('is_current_channel_route') is False:
        raise Failure('stale_route', 'This conversation is no longer the current channel route.')
    return session


def bind(api, context, selector=None, by='name', status=False, accessible=None):
    accessible = accessible or (lambda value: Path(value).is_absolute() and Path(value).is_dir())
    session = check_session(api, context)
    if status or session.get('project_id'):
        return dict(ok=True, code='current_binding' if status else 'already_bound', session_id=context['session'], project_id=session.get('project_id'), next_turn_required=False)
    project = resolve_project(api, selector, by)
    project_id = uuid(project.get('id'), 'project_id')
    resources = local_resources(api, project)
    directories = sorted({r['resource_ref'].get('local_path') for r in resources if isinstance(r['resource_ref'].get('local_path'), str) and accessible(r['resource_ref']['local_path'])})
    if not directories:
        raise Failure('directory_unavailable', 'No registered local directory is accessible on this machine.')
    if len(directories) != 1 or len(resources) != 1:
        raise Failure('ambiguous_directory', 'Project must have one unambiguous local-directory resource.', directories=directories)
    # Avoid overwriting a binding established since initial resolution.
    current = check_session(api, context)
    if current.get('project_id'):
        return dict(ok=True, code='already_bound', session_id=context['session'], project_id=current['project_id'], next_turn_required=False)
    path = '/api/chat/sessions/' + context['session']
    write_error = None
    try:
        api.call('PATCH', path, {'project_id': project_id})
    except Failure as error:
        write_error = error
    # A timeout is ambiguous: read back exactly once, never retry PATCH blindly.
    try:
        after = check_session(api, context)
    except Failure:
        raise Failure('binding_uncertain', 'Cannot verify the binding; query status before taking further action.') from None
    if after.get('project_id') != project_id:
        if write_error and not after.get('project_id'):
            raise write_error
        raise Failure('binding_conflict', 'Binding did not match the requested project; no rollback attempted.', project_id=after.get('project_id'))
    return dict(ok=True, code='bound', session_id=context['session'], project_id=project_id,
                project_name=project.get('title'), local_directory=directories[0], next_turn_required=True,
                recovered_after_write_error=write_error is not None)


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__)
    choice = parser.add_mutually_exclusive_group(required=True)
    choice.add_argument('--project')
    choice.add_argument('--status', action='store_true')
    parser.add_argument('--by', choices=['name', 'id', 'path'], default='name')
    args = parser.parse_args(argv)
    try:
        context = task_context(os.environ, Path.cwd())
        result = bind(API(context), context, args.project, args.by, args.status)
        print(json.dumps(result, ensure_ascii=True))
        return 0
    except Failure as error:
        print(json.dumps(error.payload, ensure_ascii=True))
        return 1


if __name__ == '__main__':
    sys.exit(main())
