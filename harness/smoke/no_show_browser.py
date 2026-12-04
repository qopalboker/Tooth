"""Verify APT-005 through both built panels and a local Go fixture server."""

import argparse
import json
import os
import re
import subprocess
import sys
from datetime import datetime
from urllib.parse import urlsplit
from uuid import UUID, uuid4

from playwright.sync_api import expect, sync_playwright

from phase_02_browser import local_origin


def sql(schema, statement):
    assert re.fullmatch(r"identity_test_\d+_\d+", schema)
    dsn = os.environ["BITA_TEST_IDENTITY_DB"]
    target = urlsplit(dsn)
    assert target.hostname == "127.0.0.1" and target.username == "bita_phase2"
    result = subprocess.run(
        ["psql", "-XAtq", "-v", "ON_ERROR_STOP=1", "-d", dsn, "-c", statement],
        env=dict(os.environ, PGOPTIONS=f"-c search_path={schema}"),
        capture_output=True, text=True, check=True,
    )
    return result.stdout.strip()


def visit(page, origin, path):
    result = page.goto(origin + path, wait_until="domcontentloaded")
    assert result.ok, (path, result.status)


def api(page, origin, path, *, method="GET", data=None, status=200):
    headers = {"Origin": origin}
    if method != "GET":
        realm = path.split("/")[1]
        me = api(page, origin, f"/{realm}/me")
        headers.update({"X-CSRF-Token": me["csrf_token"], "Idempotency-Key": str(uuid4())})
    result = page.request.fetch(origin + "/api/v1" + path, method=method, data=data,
                                headers=headers, max_redirects=0)
    assert result.status == status, (method, path, result.status, result.text())
    return result if status == 303 else result.json()


def click_post(page, button, path, status=200):
    with page.expect_response(lambda response: response.request.method == "POST"
                              and urlsplit(response.url).path == "/api/v1" + path) as completed:
        button.click()
    result = completed.value
    assert result.status == status, (path, result.status)


def paid_booking(patient, staff, site_origin, staff_origin, fixtures):
    thread = api(patient, site_origin, "/patient/consultations", method="POST", status=201, data={
        "tooth_selection": "unknown", "tooth_ids": [], "issue_type": "tooth_pain",
        "description": "", "consented": True, "consent_version": "consultation-v1", "consent_locale": "en",
    })
    eligible = api(staff, staff_origin, f"/staff/conversations/{thread['conversation_id']}/visit-eligibility",
                   method="PUT", data={"version": 1, "doctor_id": fixtures["doctor"]})
    booking = api(patient, site_origin, "/patient/booking-attempts", method="POST", data={
        "eligibility_id": eligible["id"], "slot_id": f"{fixtures['date']}T08:00:00+03:30", "has_booklet": False,
    })
    request = api(patient, site_origin, f"/patient/booking-attempts/{booking['id']}/finalize", method="POST", data={})
    original = str(UUID(request["appointment_request_id"]))
    path = f"/patient/appointment-requests/{original}"
    payment = api(patient, site_origin, path + "/payment-attempts", method="POST", data={})["payment"]
    redirect = api(patient, site_origin, f"/patient/payment-attempts/{payment['payment_attempt_id']}/redirect", status=303)
    callback = redirect.headers["location"].removeprefix("/api/v1")
    assert callback.startswith("/patient/payments/zibal/callback?trackId=")
    api(patient, site_origin, callback, status=303)
    request = api(patient, site_origin, path)
    assert request["status"] == "pending_review" and request["paid"]
    api(staff, staff_origin, f"/staff/appointment-requests/{original}/decisions", method="POST",
        data={"action": "approve", "version": request["version"]})
    return original, str(UUID(payment["payment_attempt_id"])), callback


def payment_snapshot(schema, payment):
    return json.loads(sql(schema, f"SELECT to_jsonb(p) FROM payment_attempts p WHERE p.id='{payment}'"))


def transfers(schema, payment):
    return int(sql(schema, f"SELECT count(*) FROM no_show_deposit_transfers WHERE payment_attempt_id='{payment}'"))


def mark_no_show(patient, staff, site_origin, staff_origin, fixtures, index, original):
    schema = fixtures["schema"]
    sql(schema, f"""
        UPDATE calendar_claims SET starts_at=statement_timestamp()-interval '{48 + index * 3} hours',
            ends_at=statement_timestamp()-interval '{47 + index * 3} hours' WHERE id='{original}'
    """)
    before = api(patient, site_origin, f"/patient/appointments/{original}")
    visit(staff, staff_origin, "/en/requests")
    card = staff.get_by_role("listitem").filter(has=staff.locator(f'time[datetime="{before["starts_at"]}"]'))
    card.get_by_role("button", name="Mark no-show", exact=True).click()
    click_post(staff, card.get_by_role("button", name="Confirm action"), f"/staff/appointments/{original}/actions")
    follow = next(item for item in api(patient, site_origin, "/patient/no-show-followups")["items"]
                  if item["appointment_id"] == original)
    item = f"#request-{follow['id']}"
    expect(staff.locator("#no-show-followups " + item)).to_contain_text("Missed appointment")
    visit(patient, site_origin, "/en/portal/requests")
    expect(patient.locator("#no-show-followups " + item)).to_contain_text("Waiting for a replacement time")
    expect(patient.locator("#request-history").get_by_text("No-show", exact=True)).to_be_visible()
    return follow["id"], before["starts_at"]


def pick_slot(card, day, hour):
    card.get_by_label("New date (Gregorian)").fill(day)
    times = card.get_by_label("Available time in Tehran")
    label = f"{hour:02}:00 – {hour+1:02}:00"
    expect(times.get_by_role("option", name=label)).to_have_count(1)
    return times.select_option(label=label)[0]


def check_no_horizontal_scroll(page):
    assert page.evaluate("document.documentElement.scrollWidth <= window.innerWidth")


def transfer_case(patient, staff, site_origin, staff_origin, fixtures, original, payment, callback, follow_id, past, actor, hour):
    schema = fixtures["schema"]
    day = fixtures["date"]
    page, origin = (patient, site_origin) if actor == "patient" else (staff, staff_origin)
    card = page.locator(f"#no-show-followups #request-{follow_id}")
    action = f"/{actor}/no-show-followups/{follow_id}/" + ("selection" if actor == "patient" else "decisions")
    paid_before = payment_snapshot(schema, payment)
    count_before = sql(schema, "SELECT count(*) FROM payment_attempts")
    card.get_by_role("button", name="Confirm replacement appointment").click()
    expect(card).to_contain_text("transfers the deposit already paid")
    stale_slot = pick_slot(card, day, hour)
    check_no_horizontal_scroll(page)
    owner = api(patient, site_origin, "/patient/me")["id"]
    api(staff, staff_origin, f"/staff/patients/{owner}/manual-appointments", method="POST",
        data={"doctor_id": fixtures["doctor"], "slot_id": stale_slot})
    click_post(page, card.get_by_role("button", name="Confirm", exact=True), action, status=409)
    expect(card.get_by_role("alert")).to_contain_text("Choose another time")
    assert transfers(schema, payment) == 0 and payment_snapshot(schema, payment) == paid_before
    unchanged = next(item for item in api(patient, site_origin, "/patient/no-show-followups")["items"] if item["id"] == follow_id)
    assert unchanged["status"] == "pending" and "replacement_id" not in unchanged and unchanged["can_reschedule"]

    next_slot = pick_slot(card, day, hour + 1)
    click_post(page, card.get_by_role("button", name="Confirm", exact=True), action)
    visit(patient, site_origin, "/en/portal/requests")
    visit(staff, staff_origin, "/en/requests?no_show_all=1")
    for panel in (patient, staff):
        complete = panel.locator(f"#no-show-followups #request-{follow_id}")
        expect(complete).to_contain_text("Replacement appointment confirmed")
        expect(complete).to_contain_text("The deposit was transferred to the replacement appointment.")
        expect(complete.get_by_role("button")).to_have_count(0)
        check_no_horizontal_scroll(panel)
    expect(staff.get_by_text("There are no bookings in the queue.")).to_be_visible()
    observed = next(item for item in api(patient, site_origin, "/patient/no-show-followups")["items"] if item["id"] == follow_id)
    assert observed["status"] == "rescheduled"
    replacement = api(patient, site_origin, f"/patient/appointments/{observed['replacement_id']}")
    assert replacement["status"] == "confirmed" and replacement["version"] == 1
    assert datetime.fromisoformat(replacement["starts_at"]) == datetime.fromisoformat(next_slot)
    assert replacement["no_show_appointment_id"] == original and replacement["deposit_payment_attempt_id"] == payment
    assert replacement["deposit_transferred_at"] == observed["deposit_transferred_at"]
    assert sql(schema, f"""
        SELECT op.actor_realm FROM no_show_deposit_transfers t
        JOIN appointment_operations op USING(actor_realm,actor_id,request_key)
        WHERE t.payment_attempt_id='{payment}' AND op.status_after='rescheduled'
    """) == actor
    missed = api(patient, site_origin, f"/patient/appointments/{original}")
    assert missed["status"] == "no_show" and missed["starts_at"] == past
    expect(patient.locator("#request-history").get_by_text("No-show", exact=True)).to_be_visible()
    assert transfers(schema, payment) == 1
    api(patient, site_origin, callback, status=303)
    assert sql(schema, "SELECT count(*) FROM payment_attempts") == count_before
    assert payment_snapshot(schema, payment) == paid_before
    visit(patient, site_origin, f"/en/portal/requests?request={original}")
    expect(patient.get_by_text("Payment was verified successfully.")).to_be_visible()
    expect(patient.get_by_role("button", name=re.compile("pay|gateway", re.IGNORECASE))).to_have_count(0)

    # Staff financial review displays the original transaction when the funded replacement is cancelled.
    scheduled = staff.locator("section").filter(has=staff.get_by_role("heading", name="Scheduled appointments", exact=True))
    card = scheduled.get_by_role("listitem").filter(has=staff.locator(f'time[datetime="{replacement["starts_at"]}"]'))
    card.get_by_role("button", name="Cancel at the doctor's request", exact=True).click()
    click_post(staff, card.get_by_role("button", name="Confirm action"), f"/staff/appointments/{replacement['id']}/actions")
    visit(staff, staff_origin, "/en/requests?no_show_all=1")
    review_card(staff, paid_before)
    assert payment_snapshot(schema, payment) == paid_before
    print(f"{page.viewport_size['width']}px {actor}: full-slot retry, direct confirmation, original charge, and replacement refund passed")


def review_card(staff, charge):
    track = f"zibal {charge['provider_id']}"
    card = staff.locator("#payment-review").get_by_role("listitem").filter(has=staff.get_by_text(track, exact=True))
    expect(card.get_by_text(track, exact=True)).to_be_visible()
    expect(card.get_by_text(charge["bank_reference"], exact=True)).to_be_visible()
    return card


def refund_case(patient, staff, site_origin, staff_origin, fixtures, original, payment, follow_id):
    schema = fixtures["schema"]
    charge = payment_snapshot(schema, payment)
    follow = staff.locator(f"#no-show-followups #request-{follow_id}")
    follow.get_by_role("button", name="Send for refund review").click()
    click_post(staff, follow.get_by_role("button", name="Confirm", exact=True),
               f"/staff/no-show-followups/{follow_id}/decisions")
    visit(patient, site_origin, "/en/portal/requests")
    item = next(item for item in api(patient, site_origin, "/patient/no-show-followups")["items"] if item["id"] == follow_id)
    assert item["status"] == "refund_requested" and not item["can_reschedule"] and "replacement_id" not in item
    expect(patient.locator(f"#request-{follow_id}")).to_contain_text("Sent for refund review")
    expect(patient.locator(f"#request-{follow_id}").get_by_role("button")).to_have_count(0)
    visit(staff, staff_origin, "/en/requests?no_show_all=1")
    card = review_card(staff, charge)
    path = f"/staff/refund-requests/{item['refund_id']}"
    click_post(staff, card.get_by_role("button", name="Approve refund request"), path + "/approve")
    expect(card).to_contain_text("Awaiting manual refund record")
    card.get_by_label("Optional comment").fill("Synthetic Playwright refund record")
    click_post(staff, card.get_by_role("button", name="Record completed refund"), path + "/manual-completion")
    expect(card).to_contain_text("Refund completed")
    visit(patient, site_origin, "/en/portal/requests")
    expect(patient.locator(f"#request-{follow_id}")).to_contain_text("Refund completed")
    assert transfers(schema, payment) == 0 and payment_snapshot(schema, payment) == charge
    assert api(patient, site_origin, f"/patient/appointments/{original}")["status"] == "no_show"
    print(f"{staff.viewport_size['width']}px staff and patient: independent refund approval, recording, and history passed")


def exercise(browser, site_origin, staff_origin, fixtures):
    cases = (
        (1440, "patient", 9), (1440, "staff", 11), (1440, "staff", None),
        (320, "patient", 13), (320, "staff", 15), (320, "staff", None),
    )
    for index, ((width, actor, hour), token) in enumerate(zip(cases, fixtures["patients"], strict=True)):
        screen = {"width": width, "height": 900 if width == 1440 else 700}
        with (browser.new_context(viewport=screen) as patient_context,
              browser.new_context(viewport=screen) as staff_context):
            patient_context.add_cookies([
                {"name": "bita_patient_session", "value": token, "url": site_origin, "httpOnly": True},
                {"name": "bita_locale", "value": "en", "url": site_origin},
            ])
            staff_context.add_cookies([
                {"name": "bita_staff_session", "value": fixtures["staff"], "url": staff_origin, "httpOnly": True},
            ])
            for context, origin in ((patient_context, site_origin), (staff_context, staff_origin)):
                context.set_default_timeout(8_000)
                context.route(re.compile(rf"^(?!{re.escape(origin)}/)"), lambda route: route.abort())
            patient, staff = patient_context.new_page(), staff_context.new_page()
            original, payment, callback = paid_booking(patient, staff, site_origin, staff_origin, fixtures)
            follow_id, past = mark_no_show(patient, staff, site_origin, staff_origin, fixtures, index, original)
            if hour is None:
                refund_case(patient, staff, site_origin, staff_origin, fixtures, original, payment, follow_id)
            else:
                transfer_case(patient, staff, site_origin, staff_origin, fixtures, original, payment, callback,
                              follow_id, past, actor, hour)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--site-origin", required=True)
    parser.add_argument("--staff-origin", required=True)
    parser.add_argument("--chromium", required=True)
    args = parser.parse_args()
    with sync_playwright() as playwright:
        browser = playwright.chromium.launch(executable_path=args.chromium)
        print(f"APT-005 browser acceptance on Chromium {browser.version}")
        exercise(browser, local_origin(args.site_origin, "bita.localhost"),
                 local_origin(args.staff_origin, "panel.bita.localhost"), json.load(sys.stdin))


if __name__ == "__main__":
    main()
