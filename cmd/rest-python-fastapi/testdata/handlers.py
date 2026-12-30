import os
import time
import urllib.request


def _words(params):
    time.sleep(2)
    return 200, "slow"


def _find_word(params):
    if params["status"] == "a-crash":
        raise RuntimeError("the reason of the crash")

    return int(params["status"]), 'the status "\\\n\x01ü🎉'


def _add_word(params):
    return int(params["status"]), ""


def new_rest_handlers():
    with urllib.request.urlopen(f"http://{os.environ['WORDS_HEALTH_ADDR']}/healthz") as answer:
        assert answer.read() == b"ok"

    return {"addWord": _add_word, "findWord": _find_word, "words": _words}
