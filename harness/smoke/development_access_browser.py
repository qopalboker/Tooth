import argparse
import re
import time

from playwright.sync_api import expect, sync_playwright


DESKTOP = {"width": 1440, "height": 900}
MOBILE = {"width": 360, "height": 800}


def sign_in(page, origin, username, password):
    page.goto(origin + "/en/login")
    expect(page.get_by_role("heading", name="Development Access")).to_be_visible()
    page.get_by_label("Username").fill(username)
    page.get_by_label("Password", exact=True).fill(password)
    page.get_by_role("button", name="Sign in").click()


def check_panel(page, origin, root, role=None):
    route = page.get_by_role("navigation", name="Panel navigation")
    for viewport in (DESKTOP, MOBILE):
        page.set_viewport_size(viewport)
        for tab in ("Dashboard", "Chat", "Requests", "Settings"):
            suffix = "" if tab == "Dashboard" else "/" + tab.lower()
            response = page.goto(origin + root + suffix)
            assert response.status == 200 and page.url == origin + root + suffix
            expect(route.get_by_role("link", name=re.compile(tab))).to_be_visible()
            assert page.evaluate("document.documentElement.scrollWidth <= window.innerWidth"), (role, tab, viewport)
            if role:
                expect(page.locator("header").get_by_text(role, exact=True)).to_be_visible()
    page.set_viewport_size(DESKTOP)


def verify_development(browser, site, staff):
    patient_context = browser.new_context(viewport=DESKTOP)
    patient = patient_context.new_page()
    patient.goto(site + "/en/portal/login")
    expect(patient.get_by_role("heading", name="Development Access")).to_be_visible()
    expect(patient.get_by_text("demo-doctor", exact=False)).to_have_count(0)
    mobile = patient.locator("dd").nth(0).inner_text()
    otp = patient.locator("dd").nth(1).inner_text()
    patient.locator('input[name="mobile"]').fill(mobile)
    sent_at = time.monotonic()
    patient.get_by_role("button", name="Send code").click()
    patient.locator('[autocomplete="one-time-code"]').fill(otp)
    patient.get_by_role("button", name="Continue", exact=True).click()
    patient.wait_for_url(site + "/en/portal")
    check_panel(patient, site, "/en/portal")
    patient.goto(site + "/en/portal/chat")
    patient.get_by_role("link", name=re.compile("Tooth pain")).click()
    expect(patient.get_by_text("Demo doctor", exact=True)).to_be_visible()
    expect(patient.get_by_text("example.invalid", exact=False)).to_have_count(0)

    admin_context = browser.new_context(viewport=DESKTOP)
    admin = admin_context.new_page()
    sign_in(admin, staff, "admin", "123456789")
    admin.wait_for_url(staff + "/en/setup")
    admin.goto(staff + "/en/settings")
    expect(admin.get_by_role("heading", name="Change your password")).to_be_visible()
    admin.set_viewport_size(MOBILE)
    admin.get_by_label("Current password").fill("123456789")
    admin.get_by_label("New password", exact=True).fill("browser-demo-admin-replacement")
    admin.get_by_label("Confirm new password").fill("browser-demo-admin-replacement")
    admin.get_by_role("button", name="Change password and continue").click()
    admin.wait_for_url(staff + "/en")
    check_panel(admin, staff, "/en", "Superadmin")
    admin.goto(staff + "/en/settings")
    accounts = admin.locator('section[aria-labelledby="staff-accounts-heading"]')
    expect(accounts.get_by_text("Profile complete").first).to_be_visible()
    accounts.get_by_text("Create account", exact=True).click()
    form = accounts.locator("details form").first
    form.get_by_label("Username").fill("browser-new-doctor")
    form.get_by_role("combobox").select_option("doctor")
    form.get_by_label("Doctor display name").fill("Browser Display")
    form.get_by_label("New password").fill("browser-doctor-personal-pass")
    form.get_by_role("button", name="Add account").click()
    expect(accounts.get_by_text("Account updated.", exact=True)).to_be_visible()
    expect(accounts.get_by_text("Profile incomplete", exact=True)).to_be_visible()

    for role in ("Doctor", "Assistant", "Secretary"):
        context = browser.new_context(viewport=DESKTOP)
        page = context.new_page()
        suffix = role.lower()
        sign_in(page, staff, "demo-" + suffix, "bita-demo-" + suffix)
        page.wait_for_url(staff + "/en")
        check_panel(page, staff, "/en", role)
        page.goto(staff + "/en/settings")
        expect(page.get_by_role("heading", name="Staff accounts")).to_have_count(0)
        context.close()

    new_context = browser.new_context(viewport=MOBILE)
    new_doctor = new_context.new_page()
    sign_in(new_doctor, staff, "browser-new-doctor", "browser-doctor-personal-pass")
    new_doctor.wait_for_url(staff + "/en/setup")
    expect(new_doctor.get_by_label("Display name for patients")).to_have_value("Browser Display")
    new_doctor.get_by_label("Internal first name").fill("Fixture")
    new_doctor.get_by_role("button", name="Save for later").click()
    expect(new_doctor.get_by_text("Profile saved.", exact=True)).to_be_visible()
    new_doctor.reload()
    expect(new_doctor.get_by_label("Internal first name")).to_have_value("Fixture")
    new_doctor.goto(staff + "/en/chat")
    new_doctor.wait_for_url(staff + "/en/setup")
    new_doctor.get_by_label("Internal last name").fill("Doctor")
    new_doctor.get_by_label("Work contact email").fill("browser-doctor@example.invalid")
    new_doctor.get_by_label("Specialty").fill("Demo endodontics")
    new_doctor.get_by_role("button", name="Save and open dashboard").click()
    new_doctor.wait_for_url(staff + "/en")

    landing_context = browser.new_context(viewport=MOBILE)
    landing = landing_context.new_page()
    landing.goto(site + "/en/consultation")
    landing.get_by_label("First name").fill("Synthetic")
    landing.get_by_label("Last name").fill("Form")
    landing.get_by_label("Mobile number").fill(mobile)
    landing.get_by_label("Concern type").select_option("other")
    landing.get_by_role("checkbox", name="I don't know which tooth is causing the problem").check()
    landing.get_by_role("button", name="Review form").click()
    landing.locator("[data-consent-version]").check()
    landing.get_by_role("button", name="Confirm and continue to CAPTCHA").click()
    expect(landing.get_by_text("Development/Test CAPTCHA", exact=True)).to_be_visible()
    expect(landing.get_by_role("button", name="Send verification code")).to_be_disabled()
    time.sleep(max(0, 31 - (time.monotonic() - sent_at)))
    landing.get_by_role("button", name="Solve mock CAPTCHA").click()
    landing.get_by_role("button", name="Send verification code").click()
    landing.locator('[autocomplete="one-time-code"]').fill(otp)
    landing.get_by_role("button", name="Verify code").click()
    landing.wait_for_url(re.compile(re.escape(site) + r"/en/portal/chat/"))
    patient.goto(site + "/fa/portal")
    expect(patient.locator("html")).to_have_attribute("dir", "rtl")
    admin.goto(staff + "/fa/settings")
    expect(admin.locator("html")).to_have_attribute("dir", "rtl")
    print("Patient and four staff roles passed desktop/mobile. Password setup, staff onboarding, OTP and mock CAPTCHA passed.")


def verify_release(browser, site, staff):
    page = browser.new_page(viewport=MOBILE)
    for origin, path, endpoint in (
        (site, "/en/portal/login", "/api/v1/public/development-access"),
        (staff, "/en/login", "/api/v1/staff/development-access"),
    ):
        page.goto(origin + path)
        expect(page.get_by_role("heading", name="Development Access")).to_have_count(0)
        assert page.request.get(origin + endpoint).status == 404
    assert page.request.get(site + "/api/v1/public/development-captcha").status == 404
    print("Release UI and API omitted development access and mock CAPTCHA.")


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("--site-origin", required=True)
    parser.add_argument("--staff-origin", required=True)
    parser.add_argument("--chromium", required=True)
    parser.add_argument("--mode", choices=("development", "release"), required=True)
    args = parser.parse_args()
    with sync_playwright() as playwright:
        browser = playwright.chromium.launch(executable_path=args.chromium, args=["--no-sandbox"])
        if args.mode == "development":
            verify_development(browser, args.site_origin, args.staff_origin)
        else:
            verify_release(browser, args.site_origin, args.staff_origin)
        browser.close()
