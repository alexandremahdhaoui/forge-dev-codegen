import asyncio
import signal
import threading
import time


class Config:
    def __init__(self, app, log_level, timeout_graceful_shutdown):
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
        request = connection.makefile("rb")
        method, path = request.readline().decode().split(" ")[:2]
        length = 0

        while (header := request.readline().decode().lower()) != "\r\n":
            if header.startswith("content-length:"):
                length = int(header.partition(":")[2])

        request.read(length)
        response = asyncio.run(self.config.app.answer(method, path))
        body = response.content
        headers = {**response.headers, "content-length": len(body), "connection": "close"}
        lines = [f"HTTP/1.1 {response.status_code} OK", *(f"{name}: {value}" for name, value in headers.items()), "", ""]
        connection.sendall("\r\n".join(lines).encode() + body)
        connection.close()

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
