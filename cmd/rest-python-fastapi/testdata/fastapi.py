import re

from starlette.exceptions import HTTPException
from starlette.routing import Match


class Request:
    def __init__(self, app, scope):
        self.app = app
        self.scope = scope
        self.path_params = scope["path_params"]


class Response:
    def __init__(self, status_code, content, media_type, headers=None):
        self.status_code = status_code
        self.content = content if isinstance(content, bytes) else content.encode()
        self.headers = {"content-type": media_type, **(headers or {})}


class Route:
    def __init__(self, path, endpoint, methods):
        self.endpoint = endpoint
        self.methods = set(methods)
        self.regex = re.compile(re.sub(r"{(\w+)}", r"(?P<\1>[^/]+)", path) + "$")

    def matches(self, scope):
        found = self.regex.match(scope["path"])
        if not found:
            return Match.NONE, {}
        return Match.FULL if scope["method"] in self.methods else Match.PARTIAL, {"path_params": found.groupdict()}


class FastAPI:
    def __init__(self):
        self.routes = []
        self.handlers = {}

    def add_api_route(self, path, endpoint, methods):
        self.routes.append(Route(path, endpoint, methods))

    def add_exception_handler(self, error, handler):
        self.handlers[error] = handler

    async def answer(self, method, path):
        scope = {"method": method, "path": path, "path_params": {}}
        status = 404

        for route in self.routes:
            match, more = route.matches(scope)
            if match == Match.FULL:
                return route.endpoint(Request(self, {**scope, **more}))
            if match == Match.PARTIAL:
                status = 405

        return await self.handlers[HTTPException](Request(self, scope), HTTPException(status))
