"""Northflank Sandbox process composition, not an application requirement.

The API starts independently of the optional loopback learner. An ML exit is
reported and reaped without terminating the API; an API exit still stops the
deployment so the platform can restart it. ML_DISABLE=1 skips ML and removes
ML_JUDGMENT_URL from the API environment for deterministic-only operation.

Seeded learner: when ML_SEED_PATH points at a baked seed database, it is
installed as ML_MODEL_PATH only if the live database is missing or shows
zero learning (empty events table). A database that already recorded
feedback is never overwritten. ML_SEED_DISABLE=1 skips seeding. A corrupt
live database fails loud so an operator decides.

Maintenance marker: /data/waypoint-maintenance is the release contract.
While it exists at boot, the runtime answers /readyz with "maintenance"
from a generated docroot and starts neither the ML sidecar nor the API,
so the migration owns the only write path. The release workflow creates
and removes the marker and restarts the service; the service command
never changes.
"""
import os
import shutil
import signal
import sqlite3
import subprocess
import sys
import time

MAINTENANCE_MARKER = "/data/waypoint-maintenance"
MAINTENANCE_ROOT = "/tmp/waypoint-maintenance"


def serve_maintenance():
    """Serve /readyz as maintenance without touching application writers.

    The docroot is generated outside /data, so the process exposes no
    database file and no application state.
    """
    os.makedirs(MAINTENANCE_ROOT, exist_ok=True)
    with open(os.path.join(MAINTENANCE_ROOT, "readyz"), "w", encoding="utf-8") as ready:
        ready.write("maintenance\n")
    os.execv(sys.executable, [
        sys.executable, "-m", "http.server", os.environ.get("PORT", "8787"),
        "--bind", "0.0.0.0", "--directory", MAINTENANCE_ROOT,
    ])


def maybe_install_seed():
    """Install the baked learner seed iff the live database never learned.

    Returns True when the seed was installed, False when live state was
    kept or seeding is disabled/unavailable. Never raises: any failure
    leaves startup to proceed so an optional learner cannot block the API.
    """
    seed = os.environ.get("ML_SEED_PATH", "")
    target = os.environ.get("ML_MODEL_PATH", "/data/ml.sqlite3")
    if os.environ.get("ML_SEED_DISABLE", "") == "1" or not seed:
        return False
    if not os.path.isfile(seed):
        print(f"northflank runtime: no seed at {seed}; keeping live learner state", flush=True)
        return False
    try:
        if os.path.isfile(target):
            db = sqlite3.connect(f"file:{target}?mode=ro", uri=True)
            try:
                events = db.execute("SELECT COUNT(*) FROM events").fetchone()[0]
            finally:
                db.close()
            if events > 0:
                print("northflank runtime: live learner has recorded feedback; keeping it", flush=True)
                return False
    except sqlite3.Error as exc:
        print(f"northflank runtime: live learner database unreadable ({exc}); refusing to overwrite", flush=True)
        return False
    try:
        os.makedirs(os.path.dirname(target) or ".", exist_ok=True)
        # A live database previously opened in WAL mode leaves sidecars
        # beside the main file; replacing only the main file would wed
        # fresh seed content to stale WAL frames. Remove all three so the
        # install is a clean replace.
        for suffix in ("-wal", "-shm", "-journal"):
            try:
                os.unlink(target + suffix)
            except FileNotFoundError:
                pass
        shutil.copy2(seed, target)
    except OSError as exc:
        print(f"northflank runtime: seed install failed ({exc}); keeping live state", flush=True)
        return False
    print(f"northflank runtime: installed learner seed from {seed}", flush=True)
    return True


def run():
    if os.path.isfile(MAINTENANCE_MARKER):
        print("northflank runtime: maintenance marker present; serving maintenance", flush=True)
        serve_maintenance()
        return 0
    children = []
    stopping = False

    def stop(_signum, _frame):
        nonlocal stopping
        stopping = True

    signal.signal(signal.SIGTERM, stop)
    signal.signal(signal.SIGINT, stop)
    try:
        api_env = os.environ.copy()
        if os.environ.get("ML_DISABLE", "") == "1":
            api_env.pop("ML_JUDGMENT_URL", None)
        api = subprocess.Popen(["/app/api-boot.sh"], env=api_env)
        children.append(api)

        provider = None
        if os.environ.get("ML_DISABLE", "") != "1":
            try:
                maybe_install_seed()
                provider = subprocess.Popen([
                    sys.executable, "/app/ml/server.py", "--host", "127.0.0.1", "--port", "8766",
                ])
                children.append(provider)
            except Exception as exc:
                # ML is optional at process composition. Seeding or launch
                # failure must not take down an already-started API.
                print(f"northflank runtime: ML provider unavailable ({exc}); API continues", flush=True)
                provider = None

        while not stopping:
            if api.poll() is not None:
                raise RuntimeError(f"API child exited with status {api.returncode}")
            if provider is not None and provider.poll() is not None:
                print(f"northflank runtime: ML provider exited with status {provider.returncode}; API continues", flush=True)
                provider.wait()
                children.remove(provider)
                provider = None
            time.sleep(0.1)
        return 0
    finally:
        for child in children:
            if child.poll() is None:
                child.terminate()
        # The API's own graceful HTTP shutdown allows 15 seconds.
        deadline = time.monotonic() + 20
        for child in children:
            try:
                child.wait(timeout=max(0, deadline - time.monotonic()))
            except subprocess.TimeoutExpired:
                child.kill()
                child.wait()


if __name__ == "__main__":
    try:
        sys.exit(run())
    except Exception as exc:
        print(f"northflank runtime: {exc}", file=sys.stderr)
        sys.exit(1)
