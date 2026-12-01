"""Offline Phase 0 experiments with synthetic data. No provider is contacted."""
import contextlib
import os
import sqlite3
import tempfile
import unittest
from pathlib import Path
from urllib.parse import parse_qs, urlparse


def migrate(db, version, statements):
    """Apply one version atomically to the isolated SQLite fixture."""
    with db:
        db.execute("BEGIN")
        db.execute("CREATE TABLE IF NOT EXISTS schema_versions (version INTEGER PRIMARY KEY)")
        present = db.execute(
            "SELECT 1 FROM schema_versions WHERE version = ?", (version,)
        ).fetchone()
        if present:
            return False
        for statement in statements:
            db.execute(statement)
        db.execute("INSERT INTO schema_versions VALUES (?)", (version,))
    return True


def fixture_database(path):
    db = sqlite3.connect(path)
    migrate(db, 1, (
        "CREATE TABLE jobs (id TEXT PRIMARY KEY, attempts INTEGER NOT NULL DEFAULT 0, "
        "done INTEGER NOT NULL DEFAULT 0)",
        "CREATE TABLE events (seq INTEGER PRIMARY KEY, scope TEXT NOT NULL, kind TEXT NOT NULL)",
    ))
    return db


class MockCaptcha:
    def __init__(self):
        self.result = False
        self.calls = 0

    def check(self):
        self.calls += 1
        if isinstance(self.result, Exception):
            raise self.result
        return self.result


class MockKavenegar:
    def __init__(self):
        self.delivered = set()
        self.fail_after_acceptance = False

    def send(self, job_id):
        self.delivered.add(job_id)
        if self.fail_after_acceptance:
            self.fail_after_acceptance = False
            raise TimeoutError("synthetic response lost")


def schedule_otp(db, flow, intent, captcha, *, form_confirmed=False):
    job_id = f"{flow}:{intent}"
    with db:
        existing = db.execute("SELECT id FROM jobs WHERE id=?", (job_id,)).fetchone()
        if existing:
            return existing[0]
        if flow == "landing" and (not form_confirmed or not captcha.check()):
            raise ValueError("landing challenge is required")
        db.execute("INSERT INTO jobs(id) VALUES (?) ON CONFLICT(id) DO NOTHING", (job_id,))
    return job_id


def dispatch_once(db, job_id, sender):
    with db:
        claimed = db.execute(
            "UPDATE jobs SET attempts=attempts+1 WHERE id=? AND done=0", (job_id,)
        )
        if not claimed.rowcount:
            return "already_done"
    try:
        sender.send(job_id)
    except TimeoutError:
        return "retry"
    with db:
        db.execute("UPDATE jobs SET done=1 WHERE id=?", (job_id,))
    return "done"


class MockZibal:
    """Synthetic request/verify protocol. The sandbox merchant is a fixture literal."""

    def __init__(self):
        self.calls = 0
        self.outcome = ("order-fixture", 2_000_000)

    def verify(self, merchant, track_id):
        if merchant != "zibal" or track_id != "track-fixture":
            raise ValueError("unexpected fixture request")
        self.calls += 1
        if isinstance(self.outcome, Exception):
            raise self.outcome
        return self.outcome


class CheckoutFixture:
    def __init__(self, gateway, *, hold_active=True, patient_blocked=False):
        self.gateway = gateway
        self.amount_toman = 200_000
        self.hold_active = hold_active
        self.patient_blocked = patient_blocked
        self.state = "pending"
        self.request_id = None

    def callback(self, track_id):
        if track_id != "track-fixture":
            return "unknown_track"
        if self.state != "pending":
            return self.state
        try:
            order, amount_rial = self.gateway.verify("zibal", track_id)
        except TimeoutError:
            return "pending"
        if order != "order-fixture" or amount_rial != self.amount_toman * 10:
            return "verification_mismatch"
        if self.patient_blocked or not self.hold_active:
            self.state = "verified_unallocated"
            return self.state
        self.request_id = "request-fixture"
        self.state = "pending_review"
        return self.state


class OfflineTests(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory(prefix="bita-phase00-")
        self.addCleanup(temporary.cleanup)
        self.path = Path(temporary.name) / "fixture.sqlite"
        self.db = fixture_database(self.path)
        self.addCleanup(self.db.close)
        self.captcha = MockCaptcha()
        self.sms = MockKavenegar()
        self.gateway = MockZibal()

    def test_captcha_before_otp_and_idempotent_landing_retry(self):
        for confirmed in (False, True):
            with self.assertRaises(ValueError):
                schedule_otp(self.db, "landing", "draft", self.captcha, form_confirmed=confirmed)
        self.assertEqual(self.captcha.calls, 1)
        self.assertEqual(self.db.execute("SELECT count(*) FROM jobs").fetchone()[0], 0)
        self.assertFalse(self.sms.delivered)
        self.captcha.result = True
        job = schedule_otp(self.db, "landing", "draft", self.captcha, form_confirmed=True)
        self.captcha.result = False
        self.assertEqual(
            schedule_otp(self.db, "landing", "draft", self.captcha, form_confirmed=True), job
        )
        self.assertEqual(self.captcha.calls, 2)
        self.assertEqual(dispatch_once(self.db, job, self.sms), "done")
        self.assertEqual(self.sms.delivered, {job})

    def test_provider_failure_has_no_landing_job_and_normal_login_skips_captcha(self):
        self.captcha.result = TimeoutError("synthetic captcha service unavailable")
        with self.assertRaises(TimeoutError):
            schedule_otp(self.db, "landing", "same-id", self.captcha, form_confirmed=True)
        normal = schedule_otp(self.db, "login", "same-id", self.captcha)
        self.assertEqual(self.captcha.calls, 1)
        self.assertEqual(self.db.execute("SELECT id FROM jobs").fetchall(), [(normal,)])

    def test_worker_retries_after_restart_without_second_effect_in_fixture(self):
        job = schedule_otp(self.db, "login", "retry", self.captcha)
        self.sms.fail_after_acceptance = True
        self.assertEqual(dispatch_once(self.db, job, self.sms), "retry")
        with contextlib.closing(fixture_database(self.path)) as restarted:
            self.assertEqual(dispatch_once(restarted, job, self.sms), "done")
            self.assertEqual(dispatch_once(restarted, job, self.sms), "already_done")
            self.assertEqual(
                restarted.execute("SELECT attempts,done FROM jobs").fetchone(), (2, 1)
            )
        self.assertEqual(self.sms.delivered, {job})

    def test_migration_versions_retry_and_rollback(self):
        self.assertFalse(migrate(self.db, 1, ("invalid SQL not reached",)))
        with self.assertRaises(sqlite3.OperationalError):
            migrate(self.db, 2, (
                "CREATE TABLE receipt (id TEXT PRIMARY KEY)",
                "CREATE TABLE receipt (id TEXT PRIMARY KEY)",
            ))
        self.assertIsNone(self.db.execute(
            "SELECT name FROM sqlite_master WHERE name='receipt'"
        ).fetchone())
        self.assertEqual(self.db.execute("SELECT version FROM schema_versions").fetchall(), [(1,)])
        self.assertTrue(migrate(self.db, 2, ("CREATE TABLE receipt (id TEXT PRIMARY KEY)",)))

    def test_verify_amount_reference_and_repeated_callback(self):
        checkout = CheckoutFixture(self.gateway)
        self.assertEqual(checkout.callback("fixture-unknown"), "unknown_track")
        self.assertEqual(self.gateway.calls, 0)
        for mismatch in (("order-fixture", 200_000), ("different-order", 2_000_000)):
            self.gateway.outcome = mismatch
            self.assertEqual(checkout.callback("track-fixture"), "verification_mismatch")
            self.assertIsNone(checkout.request_id)
        self.gateway.outcome = ("order-fixture", 2_000_000)
        self.assertEqual(checkout.callback("track-fixture"), "pending_review")
        self.assertEqual(checkout.callback("track-fixture"), "pending_review")
        self.assertEqual(self.gateway.calls, 3)
        self.assertEqual(checkout.request_id, "request-fixture")

    def test_verify_timeout_then_late_or_blocked_payment(self):
        for hold_active, blocked in ((False, False), (True, True)):
            with self.subTest(hold_active=hold_active, blocked=blocked):
                checkout = CheckoutFixture(
                    self.gateway, hold_active=hold_active, patient_blocked=blocked
                )
                self.gateway.outcome = TimeoutError("synthetic verify timeout")
                self.assertEqual(checkout.callback("track-fixture"), "pending")
                self.gateway.outcome = ("order-fixture", 2_000_000)
                self.assertEqual(checkout.callback("track-fixture"), "verified_unallocated")
                self.assertIsNone(checkout.request_id)

    def test_private_s3_sdk_contract_with_stub(self):
        import botocore.session
        from botocore.config import Config
        from botocore.stub import Stubber

        session = botocore.session.Session()
        configuration = self.path.with_name("aws-fixture.ini")
        configuration.write_text("[default]\n")
        session.set_config_variable("config_file", str(configuration))
        session.set_config_variable("credentials_file", os.devnull)
        session.set_config_variable("profile", "default")
        bucket = "bita-fixture"
        key = "private/synthetic-object"
        sdk = session.create_client(
            "s3", region_name="us-east-1", endpoint_url="https://storage.fixture.invalid",
            aws_access_key_id="fixture-access", aws_secret_access_key="fixture-nonsecret",
            config=Config(signature_version="s3v4", s3={"addressing_style": "path"}),
        )
        with contextlib.closing(sdk), Stubber(sdk) as stub:
            params = {"Bucket": bucket, "Key": key, "Body": b"synthetic-image",
                      "ContentType": "image/png"}
            stub.add_response("put_object", {"ETag": '"synthetic"'}, params)
            self.assertEqual(sdk.put_object(**params)["ETag"], '"synthetic"')
            stub.assert_no_pending_responses()
            signed = urlparse(sdk.generate_presigned_url(
                "get_object", Params={"Bucket": bucket, "Key": key}, ExpiresIn=30
            ))
        self.assertEqual(signed.hostname, "storage.fixture.invalid")
        self.assertEqual(parse_qs(signed.query)["X-Amz-Expires"], ["30"])
        self.assertIn("X-Amz-Signature", parse_qs(signed.query))


if __name__ == "__main__":
    unittest.main(verbosity=2)
