import os
import time
import urllib.request


def _words(params):
    time.sleep(2)
    return 200, "slow"


def new_rest_handlers():
    with urllib.request.urlopen(f"http://{os.environ['WORDS_HEALTH_ADDR']}/healthz") as answer:
        assert answer.read() == b"ok"

    return {"words": _words}
