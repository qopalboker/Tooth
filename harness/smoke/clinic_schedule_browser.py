#!/usr/bin/env python3
"""Verify schedule editing against a disposable loopback Staff and API stack."""
import argparse
import os

from playwright.sync_api import expect, sync_playwright

from phase_02_browser import create_doctor, local_origin, login_staff


def exercise(browser, origin, username, password):
    with browser.new_context(viewport={"width": 320, "height": 780}, timezone_id="Pacific/Honolulu") as context:
        page = context.new_page()
        login_staff(page, origin, username, password)
        doctor = create_doctor(page)
        page.goto(f"{origin}/en/settings")
        stale = context.new_page()
        stale.goto(f"{origin}/fa/settings")
        form = page.get_by_role("region", name="Clinic schedule")
        form_fa = stale.get_by_role("region", name="برنامه کاری مطب")

        expect(page.locator("html")).to_have_attribute("dir", "ltr")
        expect(stale.locator("html")).to_have_attribute("dir", "rtl")
        expect(page.get_by_text("Hours are in Tehran time.", exact=False)).to_be_visible()
        duration = page.get_by_label("Default appointment duration (minutes)")
        expect(duration).to_have_value("60")
        assert duration.locator("option").evaluate_all("(options) => options.map(option => option.value)") == [
            "30", "45", "60", "90", "120"
        ]
        expect(page.get_by_text("Start interval (minutes)", exact=True)).to_be_visible()
        expect(page.get_by_text("Simultaneous bookings per doctor", exact=True)).to_be_visible()
        expect(page.get_by_text("Booking horizon (days)", exact=True)).to_be_visible()
        duration.select_option("45")
        monday = page.get_by_role("group", name="Monday", exact=True)
        for start, end in [("09:00", "12:00"), ("13:00", "18:00")]:
            monday.get_by_role("button", name="Add working period").click()
            monday.get_by_label("Start", exact=True).last.fill(start)
            monday.get_by_label("End", exact=True).last.fill(end)
        page.get_by_role("button", name="Add date override").click()
        page.get_by_label("Date", exact=True).fill("2027-03-21")
        assert page.evaluate("document.documentElement.scrollWidth <= window.innerWidth")

        requests = []

        def drop_first_save_response(route):
            if route.request.method != "PUT":
                route.continue_()
                return
            requests.append(route.request.headers["idempotency-key"])
            if len(requests) == 1:
                assert route.fetch().ok
                route.abort()
            else:
                route.continue_()

        page.route("**/api/v1/staff/calendar/schedule", drop_first_save_response)
        save = page.get_by_role("button", name="Save schedule")
        save.click()
        expect(form.get_by_role("alert")).to_have_text("The save could not be confirmed. Try again.")
        save.click()
        expect(form.get_by_role("status")).to_have_text("Schedule saved.")
        assert len(requests) == 2 and requests[0] == requests[1]
        page.reload()
        expect(duration).to_have_value("45")
        expect(monday.get_by_label("Start", exact=True)).to_have_count(2)
        expect(page.get_by_label("Date", exact=True)).to_have_value("2027-03-21")

        duration_fa = stale.get_by_label("مدت پیش‌فرض نوبت (دقیقه)")
        duration_fa.select_option("90")
        save_fa = stale.get_by_role("button", name="ذخیره برنامه")
        save_fa.click()
        expect(form_fa.get_by_role("alert")).to_contain_text("برنامه تغییر کرده است")
        stale.reload()
        expect(duration_fa).to_have_value("45")
        saturday = stale.get_by_role("group", name="شنبه", exact=True)
        saturday.get_by_role("button", name="افزودن بازه کاری").click()
        saturday.get_by_label("شروع", exact=True).fill("۰۹:۰۰")
        saturday.get_by_label("پایان", exact=True).fill("۱۲:۳۰")
        save_fa.click()
        expect(form_fa.get_by_role("status")).to_have_text("برنامه ذخیره شد.")
        assert stale.evaluate("document.documentElement.scrollWidth <= window.innerWidth")
        data = context.request.get(f"{origin}/api/v1/staff/calendar/schedule").json()
        assert data["time_zone"] == "Asia/Tehran" and data["version"] == 3
        assert data["rules"][-1] == {"weekday": 6, "windows": [{"start": "09:00", "end": "12:30"}]}
        assert data["exceptions"] == [{"date": "2027-03-21", "windows": []}]

    with browser.new_context() as context:
        page = context.new_page()
        login_staff(page, origin, *doctor)
        page.goto(f"{origin}/en/settings")
        expect(page.get_by_role("heading", name="Clinic schedule")).to_have_count(0)
        assert context.request.get(f"{origin}/api/v1/staff/calendar/schedule").status == 403


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--staff-origin", required=True)
    parser.add_argument("--chromium", required=True)
    args = parser.parse_args()
    origin = local_origin(args.staff_origin, "127.0.0.1")
    username = os.environ["BITA_BOOTSTRAP_STAFF_USERNAME"]
    password = os.environ["BITA_BOOTSTRAP_STAFF_PASSWORD"]
    with sync_playwright() as playwright:
        browser = playwright.chromium.launch(executable_path=args.chromium)
        exercise(browser, origin, username, password)
        print(f"Clinic schedule smoke passed on Chromium {browser.version} (fa/en, 320px, Pacific/Honolulu).")
        browser.close()


if __name__ == "__main__":
    main()
