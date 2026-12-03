"""Exercise staff visit eligibility, both patient summaries, and booklet submission."""

import argparse
import os
import secrets
from datetime import datetime, timedelta
from zoneinfo import ZoneInfo

from phase_02_browser import create_doctor, local_origin, login_patient, login_staff
from playwright.sync_api import expect, sync_playwright


def exercise(browser, site_origin, staff_origin, width):
    username = os.environ["BITA_BOOTSTRAP_STAFF_USERNAME"]
    password = os.environ["BITA_BOOTSTRAP_STAFF_PASSWORD"]
    date = (datetime.now(ZoneInfo("Asia/Tehran")).date() + timedelta(days=1)).isoformat()

    with (
        browser.new_context(viewport={"width": width, "height": 780}, timezone_id="Pacific/Honolulu") as staff_context,
        browser.new_context(viewport={"width": width, "height": 780}, timezone_id="Pacific/Honolulu") as patient_context,
    ):
        staff = staff_context.new_page()
        login_staff(staff, staff_origin, username, password)
        doctor = create_doctor(staff)
        assert staff.evaluate("""async date => {
            const account = await fetch('/api/v1/staff/me').then(r => r.json());
            const path = '/api/v1/staff/calendar/schedule';
            const current = await fetch(path).then(r => r.json());
            const response = await fetch(path, {
                method: 'PUT',
                headers: {
                    'Content-Type': 'application/json',
                    'X-CSRF-Token': account.csrf_token,
                    'Idempotency-Key': crypto.randomUUID(),
                },
                body: JSON.stringify({
                    version: current.version, default_duration_minutes: 60, rules: [],
                    exceptions: [{ date, windows: [{start: '09:00', end: '12:00'}] }],
                }),
            });
            return response.status;
        }""", date) == 200
        staff.goto(f"{staff_origin}/en/settings")
        bank = f"Synthetic browser bank {secrets.token_hex(4)}"
        staff.get_by_label("New bank name").fill(bank)
        staff.get_by_role("button", name="Add bank").click()
        expect(staff.get_by_role("button", name="Add bank")).to_be_enabled()
        assert staff.get_by_label("Bank name", exact=True).evaluate_all(
            "(inputs, bank) => inputs.some(input => input.value === bank)", bank,
        )

        patient = patient_context.new_page()
        login_patient(patient, site_origin, os.environ["BITA_SMOKE_PATIENT_MOBILE"], os.environ["BITA_TEST_OTP"])
        patient.goto(f"{site_origin}/en/portal/requests")
        expect(patient.get_by_role("heading", name="Choose a visit time")).to_have_count(0)
        conversation = patient.evaluate("""async () => {
            const account = await fetch('/api/v1/patient/me').then(r => r.json());
            const response = await fetch('/api/v1/patient/consultations', {
                method: 'POST',
                headers: {
                    'Content-Type': 'application/json',
                    'X-CSRF-Token': account.csrf_token,
                    'Idempotency-Key': crypto.randomUUID(),
                },
                body: JSON.stringify({
                    tooth_selection: 'unknown', tooth_ids: [], issue_type: 'tooth_pain',
                    description: '', consented: true, consent_version: 'consultation-v1', consent_locale: 'en',
                }),
            });
            if (response.status !== 201) throw new Error('Could not create fixture consultation');
            return (await response.json()).conversation_id;
        }""")

        staff_context.clear_cookies()
        login_staff(staff, staff_origin, *doctor)
        staff.goto(f"{staff_origin}/en/chat/{conversation}")
        staff.get_by_role("button", name="Require an in-person visit").click()
        expect(staff.get_by_text("An in-person visit is required.")).to_be_visible()

        patient.reload()
        expect(patient.get_by_role("heading", name="Choose a visit time")).to_be_visible()
        patient.get_by_label("Visit date (Gregorian)").fill(date)
        slots = patient.get_by_label("Visit time in Tehran")
        expect(slots.get_by_role("option", name="09:00 – 10:00")).to_have_count(1)
        slots.select_option(label="09:00 – 10:00")
        patient.get_by_label("I have a booklet", exact=True).check()
        patient.get_by_role("button", name="Review summary").click()
        expect(patient.get_by_text("Bring your booklet to the visit.", exact=False)).to_be_visible()
        expect(patient.get_by_text("No online payment", exact=True)).to_be_visible()
        patient.get_by_role("button", name="Edit selection").click()
        patient.get_by_label("I am self-paying").check()
        patient.get_by_role("button", name="Review summary").click()
        expect(patient.get_by_text("Deposit: 200,000 toman", exact=True)).to_be_visible()
        expect(patient.get_by_text(bank, exact=True)).to_have_count(0)
        assert patient.evaluate("document.documentElement.scrollWidth <= window.innerWidth")

        patient.get_by_role("button", name="Edit selection").click()
        patient.get_by_label("I have a booklet", exact=True).check()
        patient.get_by_role("button", name="Review summary").click()
        patient.get_by_role("button", name="Submit request", exact=True).click()
        patient.wait_for_function("""async () => {
            const items = await fetch('/api/v1/patient/appointment-requests').then(r => r.json());
            return Array.isArray(items) && items.some(item => item.status === 'pending_review' && item.has_booklet);
        }""")
        staff.goto(f"{staff_origin}/en/requests")
        expect(staff.get_by_role("heading", name="Bookings awaiting approval")).to_be_visible()

        patient.goto(f"{site_origin}/fa/portal/requests")
        expect(patient.locator("html")).to_have_attribute("dir", "rtl")
        expect(patient.get_by_label("تاریخ مراجعه (میلادی)")).to_be_visible()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--site-origin", required=True)
    parser.add_argument("--staff-origin", required=True)
    parser.add_argument("--chromium", required=True)
    parser.add_argument("--width", type=int, default=320, choices=(320, 1440))
    args = parser.parse_args()
    with sync_playwright() as playwright:
        browser = playwright.chromium.launch(executable_path=args.chromium)
        exercise(
            browser,
            local_origin(args.site_origin, "bita.localhost"),
            local_origin(args.staff_origin, "panel.bita.localhost"),
            args.width,
        )
        print(f"Visit eligibility and booking submission passed on Chromium {browser.version} (fa/en, {args.width}px, Pacific/Honolulu).")


if __name__ == "__main__":
    main()
