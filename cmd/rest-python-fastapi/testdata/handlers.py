import os
import time
import urllib.request


def _words(params):
    time.sleep(2)
    return 200, "slow"


def _crash(params):
    raise ValueError("the first line\n" + '"é' * 20_000)


def new_rest_handlers():
    with urllib.request.urlopen(f"http://{os.environ['WORDS_HEALTH_ADDR']}/healthz") as answer:
        assert answer.read() == b"ok"

    return {"words": _words, "crash": _crash}
