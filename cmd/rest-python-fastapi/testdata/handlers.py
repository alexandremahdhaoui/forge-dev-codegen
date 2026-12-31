import os
import time
import urllib.request


def _words(params):
    time.sleep(2)
    return 200, "slow"


def _crash(params):
    raise ValueError("the first line\n" + '"é' * 20_000)


_WRONG_ANSWERS = {
    "text-as-status": ("404", "a text"),
    "bytes": (404, b"a text"),
    "surrogate": (200, "\ud800"),
    "one-value": 404,
    "no-status": (None, "a text"),
}


def _find_word(params):
    if params["status"] == "a-crash":
        raise RuntimeError("the reason of the crash")

    if params["status"] == "a-large-text":
        return 200, "a" * (8 << 20)

    if params["status"] in _WRONG_ANSWERS:
        return _WRONG_ANSWERS[params["status"]]

    return int(params["status"]), 'the status "\\\n\x01ü🎉'


def _add_word(params):
    return int(params["status"]), ""


def new_rest_handlers():
    with urllib.request.urlopen(f"http://{os.environ['WORDS_HEALTH_ADDR']}/healthz") as answer:
        assert answer.read() == b"ok"

    time.sleep(1)
    return {"addWord": _add_word, "crash": _crash, "findWord": _find_word, "words": _words}
