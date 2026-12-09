"""One deployment-wide online learner with transactional feedback delivery.

Domain evidence comes from the immutable Go prediction, never a prediction
cache. This adapter alone engineers features. SQLite commits model state, event deduplication, and owner checkpoints
together. Only this process owns the database; run one ML service per deployment.
"""
from __future__ import annotations

import copy
import hashlib
import json
import math
import os
import sqlite3
import threading
import uuid
from dataclasses import dataclass, field
from pathlib import Path

from evidence import FEATURE_BUCKETS, baseline_decision, features_from_request

MODEL_FORMAT_VERSION = 3
LEARNING_RATE = 0.1
INTERCEPT_LEARNING_RATE = 0.01
CLIP_GRADIENT = 1e12
DEFAULT_THRESHOLD_HIGH = 0.75
DEFAULT_THRESHOLD_LOW = 0.25


def _thresholds_from_env():
    high_raw = os.environ.get("ML_THRESHOLD_HIGH", str(DEFAULT_THRESHOLD_HIGH))
    low_raw = os.environ.get("ML_THRESHOLD_LOW", str(DEFAULT_THRESHOLD_LOW))
    try:
        high = float(high_raw)
        low = float(low_raw)
    except ValueError:
        raise ValueError("ML_THRESHOLD_HIGH and ML_THRESHOLD_LOW must be numbers satisfying 0 < low < high < 1")
    if not math.isfinite(high) or not math.isfinite(low) or not (0 < low < high < 1):
        raise ValueError(f"ML_THRESHOLD_LOW ({low_raw}) and ML_THRESHOLD_HIGH ({high_raw}) must satisfy 0 < low < high < 1")
    return low, high


def _sigmoid(x):
    if x < -30:
        return 0.0
    if x > 30:
        return 1.0
    return 1 / (1 + math.exp(-x))


def _log_loss_gradient(y_true, y_pred):
    if y_true == 0:
        y_mapped = -1
    else:
        y_mapped = int(y_true)
    z = y_pred * y_mapped
    if z > 18.0:
        return math.exp(-z) * -y_mapped
    if z < -18.0:
        return -y_mapped
    return -y_mapped / (math.exp(z) + 1.0)


class _OnlineLogistic:
    """Welford standard scaler plus SGD logistic regression over dict features."""

    def __init__(self, counts=None, means=None, variances=None, weights=None, intercept=0.0):
        self.counts = dict(counts) if counts is not None else {}
        self.means = dict(means) if means is not None else {}
        self.variances = dict(variances) if variances is not None else {}
        self.weights = dict(weights) if weights is not None else {}
        self.intercept = float(intercept)

    def _learn_scaler(self, x):
        for i, xi in x.items():
            count = self.counts.get(i, 0) + 1
            self.counts[i] = count
            old_mean = self.means.get(i, 0.0)
            new_mean = old_mean + (xi - old_mean) / count
            self.means[i] = new_mean
            old_var = self.variances.get(i, 0.0)
            self.variances[i] = old_var + ((xi - old_mean) * (xi - new_mean) - old_var) / count

    def _transform_one(self, x):
        out = {}
        for i, xi in x.items():
            mean = self.means.setdefault(i, 0.0)
            var = self.variances.setdefault(i, 0.0)
            denom = var ** 0.5
            out[i] = (xi - mean) / denom if denom else 0.0
        return out

    def _dot_predict(self, x):
        res = 0
        if len(x) < len(self.weights):
            for key, value in x.items():
                res += value * self.weights.get(key, 0)
        else:
            for key, value in self.weights.items():
                res += value * x.get(key, 0)
        return res + self.intercept

    def _dot_learn(self, x):
        res = 0
        for key, value in self.weights.items():
            if key in x:
                res += value * x[key]
        for key, value in x.items():
            if key not in self.weights:
                self.weights[key] = 0.0
                res += 0.0 * value
        return res + self.intercept

    def predict_proba_one(self, x):
        p = _sigmoid(self._dot_predict(self._transform_one(x)))
        return {False: 1.0 - p, True: p}

    def learn_one(self, x, y):
        self._learn_scaler(x)
        scaled = self._transform_one(x)
        loss_gradient = _log_loss_gradient(y, self._dot_learn(scaled))
        loss_gradient = float(max(min(loss_gradient * 1.0, CLIP_GRADIENT), -CLIP_GRADIENT))
        self.intercept -= INTERCEPT_LEARNING_RATE * loss_gradient
        for key, value in scaled.items():
            self.weights[key] -= LEARNING_RATE * (loss_gradient * value)

    def to_plain(self):
        return {
            "counts": [[key, value] for key, value in self.counts.items()],
            "means": [[key, value] for key, value in self.means.items()],
            "variances": [[key, value] for key, value in self.variances.items()],
            "weights": [[key, value] for key, value in self.weights.items()],
            "intercept": self.intercept,
        }

    @classmethod
    def from_plain(cls, plain):
        if not isinstance(plain, dict):
            raise ValueError("model state must be an object")

        def finite_float(name, value):
            if isinstance(value, bool) or not isinstance(value, (int, float)):
                raise ValueError(f"invalid {name} value")
            number = float(value)
            if not math.isfinite(number):
                raise ValueError(f"invalid {name} value")
            return number

        def pairs(name, kind):
            raw = plain[name]
            if not isinstance(raw, list):
                raise ValueError(f"invalid {name}")
            values = {}
            for entry in raw:
                if not isinstance(entry, (list, tuple)) or len(entry) != 2:
                    raise ValueError(f"invalid {name} entry")
                key, value = entry
                if type(key) is not int:
                    raise ValueError(f"invalid feature key in {name}")
                if key in values:
                    raise ValueError(f"duplicate feature key in {name}")
                if kind == "count":
                    if type(value) is not int or value < 0:
                        raise ValueError(f"invalid feature count in {name}")
                    values[key] = value
                elif kind == "variance":
                    number = finite_float(name, value)
                    if number < 0:
                        raise ValueError(f"negative variance in {name}")
                    values[key] = number
                else:
                    values[key] = finite_float(name, value)
            return values

        counts = pairs("counts", "count")
        means = pairs("means", "float")
        variances = pairs("variances", "variance")
        weights = pairs("weights", "float")
        # Learning inserts counts/means/variances/weights together, while
        # predict-time transforms may add means/variances-only entries for
        # unseen features. Hence means == variances, counts == weights,
        # and counts is a subset of means in serialized state.
        if set(means) != set(variances) or set(counts) != set(weights) or not set(counts) <= set(means):
            raise ValueError("inconsistent feature key sets")
        return cls(
            counts=counts,
            means=means,
            variances=variances,
            weights=weights,
            intercept=finite_float("intercept", plain["intercept"]),
        )


def _new_model():
    return _OnlineLogistic()


def _serialize_state(state):
    plain = {
        "model": state.model.to_plain(),
        "examples_seen": state.examples_seen,
        "classification_counts": dict(state.classification_counts),
        "buckets": state.buckets,
        "format_version": state.format_version,
    }
    return json.dumps(plain, allow_nan=False, separators=(",", ":")).encode("utf-8")


def _incompatible_state():
    return ValueError(
        f"incompatible learner state (expected buckets={FEATURE_BUCKETS} format=v{MODEL_FORMAT_VERSION}); "
        "configure a fresh ML_MODEL_PATH database before startup and archive the old DB; "
        "no runtime migration or silent reset is performed"
    )


def _deserialize_state(raw):
    def reject_constant(value):
        raise ValueError(f"invalid JSON constant {value}")

    try:
        plain = json.loads(raw, parse_constant=reject_constant)
    except Exception as exc:
        raise _incompatible_state() from exc
    if not isinstance(plain, dict) or "classification_counts" not in plain:
        raise _incompatible_state()
    if (
        type(plain.get("buckets")) is not int
        or type(plain.get("format_version")) is not int
        or plain["buckets"] != FEATURE_BUCKETS
        or plain["format_version"] != MODEL_FORMAT_VERSION
    ):
        raise _incompatible_state()
    try:
        examples_seen = plain["examples_seen"]
        if type(examples_seen) is not int or examples_seen < 0:
            raise ValueError("invalid examples_seen")
        classification_counts = plain["classification_counts"]
        if not isinstance(classification_counts, dict):
            raise ValueError("invalid classification_counts")
        for kind, count in classification_counts.items():
            if not isinstance(kind, str) or type(count) is not int or count < 0:
                raise ValueError("invalid classification_counts entry")
        return ModelState(
            model=_OnlineLogistic.from_plain(plain["model"]),
            examples_seen=examples_seen,
            classification_counts=dict(classification_counts),
            buckets=plain["buckets"],
            format_version=plain["format_version"],
        )
    except Exception as exc:
        raise _incompatible_state() from exc


@dataclass
class ModelState:
    model: object = field(default_factory=_new_model)
    examples_seen: int = 0
    classification_counts: dict = field(default_factory=dict)
    buckets: int = FEATURE_BUCKETS
    format_version: int = MODEL_FORMAT_VERSION


class ConflictError(ValueError):
    pass


class PaymentModelStore:
    def __init__(self, model_path: str | None = None):
        self._threshold_low, self._threshold_high = _thresholds_from_env()
        raw = model_path or os.environ.get("ML_MODEL_PATH", "")
        if not raw or not raw.strip():
            raise ValueError("ML_MODEL_PATH or model_path must name persistent storage; refusing to start without explicit persistent storage (set ML_MODEL_PATH)")
        path = Path(raw.strip())
        path.parent.mkdir(parents=True, exist_ok=True)
        self._lock = threading.Lock()
        self._db = sqlite3.connect(path, check_same_thread=False)
        self._db.execute("PRAGMA journal_mode=WAL")
        self._db.execute("PRAGMA synchronous=FULL")
        with self._db:
            self._db.execute("CREATE TABLE IF NOT EXISTS model (id INTEGER PRIMARY KEY CHECK(id=1), generation TEXT NOT NULL, revision INTEGER NOT NULL, state BLOB NOT NULL)")
            self._db.execute("CREATE TABLE IF NOT EXISTS checkpoints (owner TEXT PRIMARY KEY, cursor TEXT NOT NULL)")
            self._db.execute("CREATE TABLE IF NOT EXISTS events (owner TEXT NOT NULL, event_id TEXT NOT NULL, fingerprint TEXT NOT NULL, PRIMARY KEY(owner, event_id))")
            self._db.execute("INSERT OR IGNORE INTO model VALUES (1, ?, 0, ?)", (str(uuid.uuid4()), _serialize_state(ModelState())))
        generation, revision, raw = self._db.execute("SELECT generation, revision, state FROM model WHERE id=1").fetchone()
        self._generation, self._revision = generation, revision
        # Corrupt or incompatible state is an operator-visible startup failure.
        self._state = _deserialize_state(raw)

    def _revision_string(self):
        return f"payments-v2:b{FEATURE_BUCKETS}:h{self._threshold_high}:l{self._threshold_low}:{self._generation}:{self._revision}"

    def close(self):
        with self._lock:
            self._db.close()

    def health(self):
        with self._lock:
            self._db.execute("SELECT revision FROM model WHERE id=1").fetchone()

    def _cursor(self, owner):
        row = self._db.execute("SELECT cursor FROM checkpoints WHERE owner=?", (owner,)).fetchone()
        return row[0] if row else ""

    def state(self, owner):
        if not isinstance(owner, str) or not owner or len(owner) > 512:
            raise ValueError("owner is required")
        with self._lock:
            return {"revision": self._revision_string(), "cursor": self._cursor(owner)}

    def evaluate(self, requests):
        if not isinstance(requests, list) or len(requests) > 10000:
            raise ValueError("requests must be a bounded list")
        features = [features_from_request(request) for request in requests]
        with self._lock:
            out = []
            for request, feats in zip(requests, features):
                if self._state.classification_counts.get(request["kind"], 0) < 2:
                    decision = baseline_decision(request)
                    strong = decision != "uncertain"
                else:
                    probability = float(self._state.model.predict_proba_one(feats).get(True, 0.5))
                    decision = "supported" if probability >= self._threshold_high else "unsupported" if probability <= self._threshold_low else "uncertain"
                    strong = decision != "uncertain"
                out.append({"requestId": request["id"], "status": "ready",
                            "decision": decision,
                            "strength": "strong" if strong else "moderate"})
            return out

    def observe(self, owner, after, cursor, feedback):
        if not isinstance(owner, str) or not owner or len(owner) > 512:
            raise ValueError("owner is required")
        if not isinstance(after, str) or not isinstance(cursor, str) or not cursor or cursor <= after:
            raise ValueError("cursor must advance after")
        if not isinstance(feedback, list) or len(feedback) > 200:
            raise ValueError("feedback must be a bounded list")
        for item in feedback:
            if not isinstance(item, dict) or item.get("action") not in ("confirm", "reject"):
                raise ValueError("action must be confirm or reject")
            if not isinstance(item.get("eventId"), str) or not after < item["eventId"] <= cursor:
                raise ValueError("event must belong to checkpoint interval")
            if not isinstance(item.get("runId"), str) or not item["runId"]:
                raise ValueError("runId is required")
            features_from_request(item.get("request"))
        with self._lock:
            checkpoint = self._cursor(owner)
            if checkpoint not in (after, cursor):
                raise ConflictError("feedback checkpoint changed; reload state")
            # Work on a copy: disk failure must leave both model and checkpoint
            # unchanged in memory as well as on disk.
            candidate = copy.deepcopy(self._state)
            learned = 0
            with self._db:
                for item in feedback:
                    fingerprint = hashlib.sha256(json.dumps(item, sort_keys=True, allow_nan=False).encode()).hexdigest()
                    prior = self._db.execute("SELECT fingerprint FROM events WHERE owner=? AND event_id=?", (owner, item["eventId"])).fetchone()
                    if prior:
                        if prior[0] != fingerprint:
                            raise ConflictError("feedback event payload changed")
                        continue
                    if checkpoint == cursor:
                        raise ConflictError("retry contains a new event for the same request key")
                    feats, label = features_from_request(item["request"]), item["action"] == "confirm"
                    candidate.model.learn_one(feats, label)
                    candidate.examples_seen += 1
                    kind = item["request"]["kind"]
                    candidate.classification_counts[kind] = candidate.classification_counts.get(kind, 0) + 1
                    learned += 1
                    self._db.execute("INSERT INTO events VALUES (?, ?, ?)", (owner, item["eventId"], fingerprint))
                if learned:
                    self._db.execute("UPDATE model SET revision=?, state=? WHERE id=1", (self._revision+1, _serialize_state(candidate)))
                self._db.execute("INSERT INTO checkpoints VALUES (?, ?) ON CONFLICT(owner) DO UPDATE SET cursor=excluded.cursor", (owner, cursor))
            if learned:
                self._state = candidate
                self._revision += 1
            return {"cursor": cursor}
