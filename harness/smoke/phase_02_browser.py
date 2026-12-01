#!/usr/bin/env python3
"""Exercise the Phase 2 panels against a disposable, loopback-only fixture stack."""
import argparse
import os
from pathlib import Path
import re
import secrets
from urllib.parse import urlsplit

from playwright.sync_api import expect, sync_playwright


def local_origin(value, hostname):
    url = urlsplit(value)
    if url.scheme != "http" or url.hostname != hostname or url.port is None or (
        url.username or url.password or url.path or url.query or url.fragment
    ):
        raise ValueError(f"Expected a loopback origin for {hostname} with an explicit port")
    return value


def login_staff(page, origin, username, password):
    assert page.goto(f"{origin}/en").ok
    expect(page).to_have_url(f"{origin}/en/login")
    page.get_by_label("Username").fill(username)
    page.get_by_label("Password").fill(password)
    page.get_by_role("button", name="Sign in").click()
    expect(page.get_by_role("heading", level=1)).to_have_text("Dashboard")


def create_doctor(page):
    username = f"smoke-doctor-{secrets.token_hex(4)}"
    password = secrets.token_urlsafe(24)
    status = page.evaluate("""async input => {
      const me = await fetch('/api/v1/staff/me').then(response => response.json());
      const response = await fetch('/api/v1/staff/accounts', {
        method: 'POST',
        headers: {'Content-Type': 'application/json', 'X-CSRF-Token': me.csrf_token},
        body: JSON.stringify({...input, role: 'doctor'})
      });
      return response.status;
    }""", {"username": username, "password": password})
    assert status == 201
    return username, password


def login_patient(page, origin, mobile, code):
    assert page.goto(f"{origin}/fa/portal").ok
    expect(page).to_have_url(f"{origin}/fa/portal/login")
    expect(page.locator("html")).to_have_attribute("dir", "rtl")
    page.get_by_label("شماره موبایل").fill(mobile)
    page.get_by_role("button", name="ارسال کد", exact=True).click()
    page.get_by_label("کد تأیید").fill(code)
    page.get_by_role("button", name="ادامه", exact=True).click()
    page.get_by_label("نام", exact=True).fill("بیمار")
    page.get_by_label("نام خانوادگی").fill("آزمایشی")
    page.get_by_role("button", name="ادامه", exact=True).click()
    expect(page.get_by_role("heading", level=1)).to_have_text("داشبورد")
    page.get_by_role("link", name="تنظیمات", exact=True).click()
    page.get_by_label("دفترچه بیمه دارم").check()
    page.get_by_label("زبان", exact=True).select_option("en")
    page.get_by_role("button", name="ذخیره تنظیمات").click()
    expect(page).to_have_url(f"{origin}/en/portal/settings")
    expect(page.locator("html")).to_have_attribute("dir", "ltr")
    expect(page.get_by_label("I have an insurance booklet")).to_be_checked()
    page.goto(origin)
    expect(page).to_have_url(f"{origin}/en")
    assert page.locator('a[href*="staff"], a[href*="panel."]').count() == 0


def open_patient_record(page, mobile):
    page.get_by_role("searchbox", name="Name or mobile number").fill(mobile)
    page.get_by_role("button", name="Search", exact=True).click()
    record = page.get_by_role("link", name=f"بیمار آزمایشی {mobile}")
    expect(record).to_be_visible()
    record.click()
    expect(page.get_by_role("heading", name="بیمار آزمایشی")).to_be_visible()


def exercise(page, patient, staff_origin, site_origin, mobile):
    clock = page.get_by_role("link", name="Calendar and Tehran time")
    expect(clock).to_be_visible()
    assert page.evaluate("Intl.DateTimeFormat().resolvedOptions().timeZone") == "Pacific/Honolulu"
    assert clock.locator("time").evaluate("""element => element.textContent === new Intl.DateTimeFormat('en-GB', {
      calendar: 'persian', timeZone: 'Asia/Tehran', year: 'numeric', month: 'short',
      day: 'numeric', hour: '2-digit', minute: '2-digit', hourCycle: 'h23'
    }).format(new Date(element.dateTime))""")
    clock.click()
    expect(page.get_by_role("heading", name="Appointment calendar")).to_be_visible()
    page.get_by_role("link", name="Dashboard").click()
    open_patient_record(page, mobile)

    note = "Synthetic private Phase 2 note"
    page.get_by_label("Note text").fill(note)
    page.get_by_role("button", name="Add note").click()
    expect(page.get_by_text(note, exact=True)).to_be_visible()
    expect(page.get_by_role("button", name="Edit note")).to_have_count(0)
    expect(page.get_by_role("button", name="Delete note")).to_have_count(0)
    expect(page.get_by_text("Record viewed", exact=True)).to_be_visible()
    page.get_by_role("button", name="Block account", exact=True).click()
    expect(page.get_by_role("button", name="Unblock account")).to_be_visible()
    patient.goto(f"{site_origin}/en/portal")
    expect(patient.get_by_text("Your account is blocked.", exact=False)).to_be_visible()
    expect(patient.get_by_role("link", name="Start a free consultation")).to_have_count(0)
    patient.goto(f"{site_origin}/en/portal/requests")
    for title in ("Booking requests", "Reschedule requests", "Cancellation requests"):
        expect(patient.get_by_role("heading", name=title)).to_be_visible()
    expect(patient.get_by_text(note, exact=True)).to_have_count(0)
    expect(page.get_by_text("Account blocked", exact=True)).to_have_count(0)
    page.get_by_role("button", name="Unblock account").click()
    expect(page.get_by_role("button", name="Block account", exact=True)).to_be_visible()
    patient.goto(f"{site_origin}/en/portal")
    expect(patient.get_by_role("link", name="Start a free consultation")).to_be_visible()

    for width in (320, 768, 1440):
        for panel in (page, patient):
            panel.set_viewport_size({"width": width, "height": 950})
            expect(panel.locator("nav.panel-tabs a")).to_have_count(4)
            assert panel.evaluate("document.documentElement.scrollWidth") == width

    page.get_by_role("link", name="Settings").click()
    page.get_by_role("button", name="Sign out").click()
    expect(page).to_have_url(f"{staff_origin}/en/login")
    patient.get_by_role("link", name="Settings").click()
    patient.get_by_role("button", name="Sign out").click()
    expect(patient).to_have_url(f"{site_origin}/en/portal/login")


def manage_note(admin, mobile):
    open_patient_record(admin, mobile)
    original = "Synthetic private Phase 2 note"
    edited = "Edited synthetic private Phase 2 note"
    note = admin.get_by_role("listitem").filter(has_text=original)
    note.get_by_role("button", name="Edit note").click()
    expect(note.get_by_label("Edited note text")).to_have_value(original)
    note.get_by_label("Edited note text").fill(edited)
    note.get_by_role("button", name="Save changes").click()
    expect(admin.get_by_text(edited, exact=True)).to_be_visible()
    admin.reload()
    expect(admin.get_by_text(original, exact=True)).to_have_count(0)
    expect(admin.get_by_text(edited, exact=True)).to_be_visible()

    delete = admin.get_by_role("listitem").filter(has_text=edited).get_by_role("button", name="Delete note")
    admin.once("dialog", lambda dialog: dialog.dismiss())
    delete.click()
    expect(admin.get_by_text(edited, exact=True)).to_be_visible()
    admin.once("dialog", lambda dialog: dialog.accept())
    delete.click()
    expect(admin.get_by_text(edited, exact=True)).to_have_count(0)
    admin.reload()
    expect(admin.get_by_text("No internal notes yet.", exact=True)).to_be_visible()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--chromium", type=Path, required=True)
    parser.add_argument("--site-origin", required=True)
    parser.add_argument("--staff-origin", required=True)
    args = parser.parse_args()
    try:
        site = local_origin(args.site_origin, "bita.localhost")
        staff = local_origin(args.staff_origin, "panel.bita.localhost")
    except ValueError as err:
        parser.error(str(err))
    mobile = os.environ.get("BITA_SMOKE_PATIENT_MOBILE", "")
    code = os.environ.get("BITA_TEST_OTP", "")
    username = os.environ.get("BITA_SMOKE_STAFF_USERNAME", "")
    password = os.environ.get("BITA_SMOKE_STAFF_PASSWORD", "")
    if not re.fullmatch(r"0900000[0-9]{4}", mobile) or not re.fullmatch(r"[0-9]{6}", code) or not username or not password:
        parser.error("Provide fresh synthetic patient and staff fixtures and the local fixture OTP in the environment")

    with sync_playwright() as playwright:
        browser = playwright.chromium.launch(executable_path=args.chromium)
        options = {"viewport": {"width": 320, "height": 950}, "timezone_id": "Pacific/Honolulu"}
        patient = browser.new_page(**options)
        admin = browser.new_page(**options)
        doctor = browser.new_page(**options)
        login_patient(patient, site, mobile, code)
        login_staff(admin, staff, username, password)
        login_staff(doctor, staff, *create_doctor(admin))
        exercise(doctor, patient, staff, site, mobile)
        manage_note(admin, mobile)
        browser.close()
    print("Phase 2 Chromium smoke passed at 320, 768 and 1440 pixels")


if __name__ == "__main__":
    main()
