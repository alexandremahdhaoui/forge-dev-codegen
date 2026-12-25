class Request:
    def __init__(self, path_params):
        self.path_params = path_params


class Response:
    def __init__(self, status_code, content, media_type):
        self.status_code = status_code
        self.content = content


class FastAPI:
    def __init__(self):
        self.routes = {}

    def add_api_route(self, path, endpoint, methods):
        self.routes[path] = endpoint
