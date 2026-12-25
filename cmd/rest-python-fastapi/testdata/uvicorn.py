import signal
import threading
import time

from fastapi import Request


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
        path = connection.recv(8192).split(b" ")[1].decode()
        response = self.config.app.routes[path](Request({}))
        body = response.content.encode()
        head = f"HTTP/1.1 {response.status_code} OK\r\nContent-Length: {len(body)}\r\nConnection: close\r\n\r\n"
        connection.sendall(head.encode() + body)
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
