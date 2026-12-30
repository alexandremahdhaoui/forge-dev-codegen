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

    async def __call__(self, scope, receive, send):
        endpoint = self.routes.get(scope["path"])

        if endpoint is None:
            await self.send(send, Response(404, "Not Found", "text/plain"))
            return

        try:
            response = endpoint(Request({}))
        except Exception:
            await self.send(send, Response(500, "Internal Server Error", "text/plain"))
            raise

        await self.send(send, response)

    async def send(self, send, response):
        await send({"type": "http.response.start", "status": response.status_code, "headers": []})
        await send({"type": "http.response.body", "body": response.content.encode()})
