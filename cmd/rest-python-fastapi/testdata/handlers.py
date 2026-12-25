import time


def _words(params):
    time.sleep(2)
    return 200, "slow"


def new_rest_handlers():
    return {"words": _words}
