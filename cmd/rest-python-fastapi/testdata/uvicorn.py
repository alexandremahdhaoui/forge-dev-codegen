import asyncio
import logging
import signal
import threading
import time


class Config:
    def __init__(self, app, log_config, log_level, timeout_graceful_shutdown):
        self.app = app
        self.timeout_graceful_shutdown = timeout_graceful_shutdown


class Server:
    def __init__(self, config):
        self.config = config
        self.started = False
        self.should_exit = False

    def stop(self, number, frame):
        self.should_exit = True

    def answer(self, connection):
        asyncio.run(self.run_asgi(connection))
        connection.close()

    async def run_asgi(self, connection):
        request = connection.makefile("rb")
        method, path = request.readline().decode().split(" ")[:2]
        headers = []

        while (line := request.readline()) != b"\r\n":
            name, _, value = line.partition(b":")
            headers.append((name.lower(), value.strip()))

        request.read(int(dict(headers).get(b"content-length", 0)))
        scope = {"type": "http", "method": method, "path": path, "scheme": "http", "headers": headers}

        async def send(message):
            if message["type"] == "http.response.start":
                names = b"".join(name + b": " + value + b"\r\n" for name, value in message["headers"])
                connection.sendall(b"HTTP/1.1 %d OK\r\nConnection: close\r\n%s\r\n" % (message["status"], names))
            else:
                connection.sendall(message["body"])

        try:
            await self.config.app(scope, None, send)
        except Exception as error:
            logging.getLogger("uvicorn.error").error("Exception in ASGI application\n", exc_info=error)

    def run(self, sockets):
        signal.signal(signal.SIGTERM, self.stop)
        time.sleep(1)
        self.started = True
        listener = sockets[0]
        listener.settimeout(0.05)
        open_requests = []

        while not self.should_exit:
            try:
                connection, _ = listener.accept()
            except TimeoutError:
                continue

            connection.settimeout(None)
            open_requests.append(threading.Thread(target=self.answer, args=(connection,), daemon=True))
            open_requests[-1].start()

        end = time.monotonic() + self.config.timeout_graceful_shutdown

        for request in open_requests:
            request.join(max(end - time.monotonic(), 0))
