import asyncio
import logging
import signal
import threading
import time


class Cycle:
    def __init__(self, more_body):
        self.more_body = more_body
        self.response_complete = False


class Protocol(asyncio.Protocol):
    def __init__(self, server):
        self.loop = asyncio.get_running_loop()
        self.server = server
        self.cycle = None
        self.received = b""
        self.text = 0

    def connection_made(self, transport):
        self.transport = transport

    def connection_lost(self, error):
        pass

    def data_received(self, data):
        self.received += data
        head, end, text = self.received.partition(b"\r\n\r\n")

        if self.cycle is None and end:
            first, *lines = head.split(b"\r\n")
            method, path = first.decode().split(" ")[:2]
            named = [line.partition(b":") for line in lines]
            headers = [(name.lower(), value.strip()) for name, _, value in named]
            self.text = int(dict(headers).get(b"content-length", 0))
            self.cycle = Cycle(True)
            scope = {"type": "http", "method": method, "path": path, "scheme": "http", "headers": headers}
            answer = threading.Thread(target=lambda: asyncio.run(self.run_asgi(scope)), daemon=True)
            self.server.open_requests.append(answer)
            answer.start()

        if self.cycle is not None:
            self.cycle.more_body = len(text) < self.text

    async def run_asgi(self, scope):
        def write(answer):
            self.loop.call_soon_threadsafe(self.transport.write, answer)

        async def send(message):
            if message["type"] == "http.response.start":
                names = b"".join(name + b": " + value + b"\r\n" for name, value in message["headers"])
                write(b"HTTP/1.1 %d OK\r\nConnection: close\r\n%s\r\n" % (message["status"], names))
            else:
                write(message["body"])

        try:
            await self.server.config.app(scope, None, send)
        except Exception as error:
            logging.getLogger("uvicorn.error").error("Exception in ASGI application\n", exc_info=error)

        self.cycle.response_complete = True
        self.loop.call_soon_threadsafe(self.transport.close)


class Config:
    def __init__(self, app, log_config, log_level, timeout_graceful_shutdown):
        self.app = app
        self.timeout_graceful_shutdown = timeout_graceful_shutdown

    def load(self):
        self.http_protocol_class = Protocol


class Server:
    def __init__(self, config):
        self.config = config
        self.started = False
        self.should_exit = False
        self.open_requests = []

    def stop(self, number, frame):
        self.should_exit = True

    def run(self, sockets):
        signal.signal(signal.SIGTERM, self.stop)
        time.sleep(1)
        asyncio.run(self.serve(sockets[0]))

    async def serve(self, listener):
        loop = asyncio.get_running_loop()
        listening = await loop.create_server(lambda: self.config.http_protocol_class(self), sock=listener)
        self.started = True

        while not self.should_exit:
            await asyncio.sleep(0.05)

        listening.close()
        end = time.monotonic() + self.config.timeout_graceful_shutdown

        while time.monotonic() < end and any(request.is_alive() for request in self.open_requests):
            await asyncio.sleep(0.05)

        await asyncio.sleep(0.1)
