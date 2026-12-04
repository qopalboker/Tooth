"""Capture the BITA UI matrix against an isolated foundationdev stack."""

import argparse
import base64
import json
import os
import re
import secrets
from datetime import datetime, timedelta
from pathlib import Path
from urllib.parse import urlsplit
from zoneinfo import ZoneInfo

from playwright.sync_api import TimeoutError, expect, sync_playwright

from development_access_browser import sign_in
from phase_02_browser import local_origin

WIDTHS = (320, 360, 390, 768, 1024, 1440)
LOCALES = ("en", "fa")
ROLES = ("Doctor", "Assistant", "Secretary", "Superadmin")
PUBLIC = ("", "/services", "/doctor", "/faq", "/contact", "/privacy", "/terms",
          "/consultation", "/consultation/check", "/portal/login")
TAB_PATHS = ("", "/chat", "/requests", "/settings")
MOBILE = "09000000000"
ADMIN_PASSWORD = "audit-synthetic-admin-replacement"
PROBE = """() => {
    const width = document.documentElement.clientWidth;
    const elements = [...document.querySelectorAll('body *')].filter(el => {
        const rect = el.getBoundingClientRect();
        return rect.width && rect.height && getComputedStyle(el).visibility === 'visible';
    });
    const describe = el => ({
        tag: el.tagName.toLowerCase(), text: el.textContent.trim().slice(0, 90),
        class: typeof el.className === 'string' ? el.className : '',
    });
    const overflow = elements.filter(el => {
        const rect = el.getBoundingClientRect();
        return rect.left < -1 || rect.right > width + 1;
    }).slice(0, 12).map(describe);
    const smallTargets = elements.filter(el => {
        const rect = el.getBoundingClientRect();
        return el.matches('a[href],button,summary,select') && (rect.width < 24 || rect.height < 24);
    }).map(describe);
    const tabs = document.querySelector('nav.panel-tabs');
    const composer = document.querySelector('main form textarea');
    return {
        width, horizontal: document.documentElement.scrollWidth - width, overflow, smallTargets,
        lang: document.documentElement.lang, dir: document.documentElement.dir,
        font: getComputedStyle(document.body).fontFamily,
        headings: [...document.querySelectorAll('h1')].map(el => el.textContent.trim()),
        region: [...document.querySelectorAll('main')].length,
        tabs: tabs ? {top: Math.round(tabs.getBoundingClientRect().top),
            bottom: Math.round(tabs.getBoundingClientRect().bottom),
            active: tabs.querySelectorAll('[aria-current=page]').length} : null,
        composerTop: composer ? Math.round(composer.getBoundingClientRect().top) : null,
    };
}"""


class Audit:
    def __init__(self, browser, args):
        self.browser = browser
        self.site = args.site_origin
        self.staff = args.staff_origin
        self.output = args.output
        self.strict = args.strict
        self.rows = []
        self.interactions = []

    def context(self):
        return self.browser.new_context(
            viewport={"width": 390, "height": 780}, reduced_motion="reduce",
            timezone_id="Pacific/Honolulu",
        )

    def capture(self, page, role, locale, width, name, response_status=None):
        page.evaluate("document.fonts.ready")
        result = page.evaluate(PROBE)
        path = urlsplit(page.url)
        label = f"{role.lower()}-{locale}-{width}-{name}"
        page.screenshot(path=self.output / f"{label}.jpg", type="jpeg", quality=76,
                        animations="disabled")
        row = dict(role=role, route=path.path, query=path.query, case=name, status=response_status,
                   viewport=width, height=page.viewport_size["height"], image=f"{label}.jpg", **result)
        self.rows.append(row)
        if response_status == 200:
            assert result["lang"] == locale and result["dir"] == ("rtl" if locale == "fa" else "ltr"), row
        if self.strict:
            assert result["horizontal"] <= 1, row
            if result["tabs"]:
                assert result["tabs"]["active"] == 1, row
                if width < 640:
                    assert 0 < result["tabs"]["bottom"] <= row["height"], row

    def matrix(self, page, role, origin, cases):
        for locale in LOCALES:
            for name, suffix, status in cases:
                for width in WIDTHS:
                    page.set_viewport_size({"width": width, "height": 680 if width < 640 else 900})
                    response = page.goto(f"{origin}/{locale}{suffix}", wait_until="domcontentloaded")
                    assert response and response.status == status, (role, locale, suffix, response)
                    if name == "thread":
                        expect(page.locator("main [data-live-state] li").first).to_be_visible()
                    if name == "chat" and role != "Superadmin":
                        expect(page.locator("main ul a").first).to_be_visible()
                    self.capture(page, role, locale, width, name, status)
        print(f"{role}: {len(cases) * len(LOCALES) * len(WIDTHS)} captures")

    def sign_in_patient(self, page):
        page.goto(self.site + "/en/portal/login")
        page.get_by_label("Mobile number").fill(MOBILE)
        page.get_by_role("button", name="Send code").click()
        code = page.locator('[autocomplete="one-time-code"]')
        if self.strict:
            expect(code).to_be_focused()
        code.fill("000000")
        page.get_by_role("button", name="Continue", exact=True).click()
        expect(page.locator("main").get_by_role("alert")).to_be_visible()
        if self.strict:
            expect(code).to_have_accessible_description("Check what you entered and try again.")
        self.capture(page, "Patient", "en", 390, "otp-error")
        code.fill(os.environ["BITA_TEST_OTP"])
        page.get_by_role("button", name="Continue", exact=True).click()
        page.wait_for_url(self.site + "/en/portal")
        self.interactions.append("Invalid OTP feedback and valid OTP sign-in")

    def seed_chat(self, patient):
        patient.goto(self.site + "/en/portal/chat")
        patient.get_by_role("link", name="Tooth pain").click()
        patient.wait_for_url("**/en/portal/chat/*")
        conversation = urlsplit(patient.url).path.rsplit("/", 1)[-1]
        field = patient.locator("main textarea")
        token = "SyntheticLongUnbrokenChatMessage" * 7
        message = patient.locator("main [data-live-state] ul").get_by_text(token, exact=True)
        expect(patient.locator("main [data-live-state] li").first).to_be_visible()
        if not message.count():
            field.fill(token)
            patient.get_by_role("button", name="Send message", exact=True).click()
            expect(message).to_be_visible()
        filename = "synthetic-uiux.png"
        if not patient.get_by_role("link", name=filename, exact=True).count():
            pixel = base64.b64decode(
                "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+jRZkAAAAASUVORK5CYII="
            )
            patient.get_by_label("Attach images or videos").set_input_files({
                "name": filename, "mimeType": "image/png", "buffer": pixel,
            })
            expect(patient.get_by_role("button", name="Remove attachment")).to_be_visible()
            self.capture(patient, "Patient", "en", 390, "attachment-preview")
            patient.get_by_role("button", name="Send message", exact=True).click()
            expect(patient.get_by_role("link", name=filename, exact=True).first).to_be_visible()
        self.interactions.append("Message submission, long text and private synthetic image upload")
        return conversation

    def visit(self, patient):
        patient.goto(self.site + "/en/portal/requests")
        existing = patient.get_by_role("link", name="Awaiting staff approval", exact=True).first
        if existing.count():
            existing.click()
        else:
            field = patient.get_by_label("Visit date (Gregorian)")
            today = datetime.now(ZoneInfo("Asia/Tehran")).date()
            slots = patient.get_by_label("Visit time in Tehran")
            for offset in range(1, 8):
                field.fill((today + timedelta(days=offset)).isoformat())
                expect(slots.or_(patient.get_by_text("There are no available times on this date."))).to_be_visible()
                if slots.count():
                    break
            slots.select_option(index=1)
            patient.get_by_label("I have a booklet", exact=True).check()
            patient.get_by_role("button", name="Review summary").click()
            expect(patient.get_by_text("No online payment", exact=True)).to_be_visible()
            self.capture(patient, "Patient", "en", 390, "booklet-summary")
            patient.get_by_role("button", name="Submit request", exact=True).click()
            self.interactions.append("Visit slots, booklet summary and successful submission")
        expect(patient).to_have_url(re.compile(r"/en/portal/requests\?request=[a-f0-9-]{36}$"))
        expect(patient.get_by_text("Awaiting staff approval", exact=True)).to_be_visible()
        appointment = patient.locator("main time").first.get_attribute("datetime")
        date = datetime.fromisoformat(appointment).astimezone(ZoneInfo("Asia/Tehran")).date().isoformat()
        request = urlsplit(patient.url)
        self.interactions.append("Booklet request detail and pending review status")
        return date, request.path.removeprefix("/en") + "?" + request.query

    def admin(self, page):
        sign_in(page, self.staff, "admin", ADMIN_PASSWORD)
        # A fresh seed has the documented first-login fixture password.
        try:
            page.wait_for_url(self.staff + "/en", timeout=2500)
            return
        except TimeoutError:
            pass
        sign_in(page, self.staff, "admin", "123456789")
        page.wait_for_url(self.staff + "/en/setup")
        self.matrix(page, "Superadmin", self.staff, [("password-setup", "/setup", 200)])
        page.goto(self.staff + "/en/setup")
        page.get_by_label("Current password").fill("123456789")
        page.get_by_label("New password", exact=True).fill(ADMIN_PASSWORD)
        page.get_by_label("Confirm new password").fill(ADMIN_PASSWORD)
        page.get_by_role("button", name="Change password and continue").click()
        page.wait_for_url(self.staff + "/en")
        self.interactions.append("Admin first-login password setup")

    def setup_profiles(self, admin):
        for role in ROLES[:-1]:
            username = "uiux-" + role.lower() + "-" + secrets.token_hex(4)
            password = "synthetic-uiux-profile-only"
            admin.goto(self.staff + "/en/settings")
            created = admin.evaluate("""async account => {
                const me = await fetch('/api/v1/staff/me').then(r => r.json());
                const response = await fetch('/api/v1/staff/accounts', {
                    method: 'POST',
                    headers: {'Content-Type': 'application/json', 'X-CSRF-Token': me.csrf_token},
                    body: JSON.stringify(account),
                });
                return response.status;
            }""", {"role": role.lower(), "username": username, "password": password,
                    **({"doctor_display_name": "Synthetic Staff"} if role == "Doctor" else {})})
            assert created == 201, (role, created)
            with self.context() as context:
                page = context.new_page()
                sign_in(page, self.staff, username, password)
                page.wait_for_url(self.staff + "/en/setup")
                self.matrix(page, role, self.staff, [("profile-setup", "/setup", 200)])
        self.interactions.append("Mandatory first-login profile forms for Doctor, Assistant and Secretary")

    def consultation_states(self, page):
        page.set_viewport_size({"width": 320, "height": 680})
        page.goto(self.site + "/en/consultation")
        page.get_by_label("First name").fill("Synthetic")
        page.get_by_label("Last name").fill("Audit")
        page.get_by_label("Mobile number").fill(MOBILE)
        page.get_by_label("Concern type").select_option("other")
        page.get_by_role("button", name="Review form").click()
        expect(page.locator("main").get_by_role("alert")).to_have_text("Check the information and selections.")
        self.capture(page, "Public", "en", 320, "consultation-error")
        page.get_by_role("checkbox", name="I don't know which tooth is causing the problem").check()
        page.get_by_role("button", name="Review form").click()
        consent = page.locator("[data-consent-version]")
        expect(consent).to_be_visible()
        if self.strict:
            expect(page.get_by_role("heading", name="Review consultation details")).to_be_focused()
        self.capture(page, "Public", "en", 320, "consultation-review")
        consent.check()
        page.get_by_role("button", name="Confirm and continue to CAPTCHA").click()
        send = page.get_by_role("button", name="Send verification code")
        expect(send).to_be_disabled()
        page.get_by_role("button", name="Solve mock CAPTCHA").click()
        expect(send).to_be_enabled()
        self.capture(page, "Public", "en", 320, "consultation-captcha")
        self.interactions.append("Consultation validation, review, consent and local mock CAPTCHA")

    def staff_interactions(self, page, thread):
        for locale, notifications in (("en", "Notifications"), ("fa", "اعلان‌ها")):
            page.set_viewport_size({"width": 320, "height": 680})
            page.goto(f"{self.staff}/{locale}/chat/{thread}")
            expect(page.locator("main [data-live-state] li").first).to_be_visible()
            toggle = page.locator("header summary").filter(has_text=notifications)
            toggle.focus()
            page.keyboard.press("Enter")
            popup = toggle.locator("xpath=following-sibling::div")
            expect(popup).to_be_visible()
            self.capture(page, "Doctor", locale, 320, "notifications-open")
            if self.strict:
                rect = popup.bounding_box()
                assert rect and rect["x"] >= 0 and rect["x"] + rect["width"] <= 320
                page.keyboard.press("Escape")
                expect(popup).to_be_hidden()
                expect(toggle).to_be_focused()
        self.interactions.append("Keyboard-open notification disclosure in RTL/LTR")

    def chat_states(self, page, thread):
        url = f"{self.site}/en/portal/chat/{thread}"
        page.set_viewport_size({"width": 320, "height": 520})
        endpoint = "**/api/v1/patient/conversations/" + thread + "/messages*"
        pending = []
        failing = False

        def handler(request):
            if failing:
                request.fulfill(status=503, content_type="application/json", body="{}")
            else:
                pending.append(request)
        page.route(endpoint, handler)
        try:
            page.goto(url)
            heading = page.get_by_role("heading", name="Messages")
            expect(heading).to_be_visible()
            heading.scroll_into_view_if_needed()
            self.capture(page, "Patient", "en", 320, "chat-history-loading")
            if self.strict:
                expect(page.get_by_text("Loading messages…")).to_be_visible()
            assert pending
            failing = True
            for request in pending.copy():
                request.fulfill(status=503, content_type="application/json", body="{}")
            alert = page.get_by_text("Could not load messages.")
            expect(alert).to_be_visible()
            alert.scroll_into_view_if_needed()
            self.capture(page, "Patient", "en", 320, "chat-history-error")
        finally:
            page.unroute(endpoint, handler)
        page.get_by_role("button", name="Try again").click()
        expect(page.locator("main [data-live-state] li").first).to_be_visible()
        field = page.get_by_role("textbox", name="Message", exact=True)
        field.press("End")
        field.fill("Synthetic keyboard interaction")
        expect(field).to_be_focused()
        self.capture(page, "Patient", "en", 320, "short-chat-viewport")
        if self.strict:
            page.get_by_role("link", name="Write a message").focus()
            page.keyboard.press("Enter")
            expect(field).to_be_focused()
            page.get_by_role("link", name="فارسی").click()
            expect(page).to_have_url(f"{self.site}/fa/portal/chat/{thread}")
        self.interactions.append("Delayed message history, HTTP 503 feedback, retry and composer keyboard")

    def run(self):
        with self.context() as public:
            page = public.new_page()
            cases = [(suffix.strip("/").replace("/", "-") or "home", suffix, 200) for suffix in PUBLIC]
            cases += [("missing", "/uiux-nonexistent", 404)]
            self.matrix(page, "Public", self.site, cases)
            self.matrix(page, "Staff-entry", self.staff, [("login", "/login", 200), ("missing", "/uiux-nonexistent", 404)])
            for origin in (self.site, self.staff):
                assert page.goto(origin).ok and urlsplit(page.url).path in ("/fa", "/en", "/fa/login", "/en/login")
            for endpoint in ("/robots.txt", "/sitemap.xml"):
                assert page.request.get(self.site + endpoint).ok
            page.goto(self.site + "/en")
            page.get_by_role("link", name="فارسی").focus()
            page.keyboard.press("Enter")
            expect(page.locator("html")).to_have_attribute("dir", "rtl")
            page.goto(self.site)
            assert urlsplit(page.url).path == "/fa"
            self.interactions.append("Keyboard locale switch, persistent cookie and crawler endpoints")
            self.consultation_states(page)

        with self.context() as context:
            patient = context.new_page()
            self.sign_in_patient(patient)
            thread = self.seed_chat(patient)
            cases = [(suffix[1:] or "dashboard", "/portal" + suffix, 200) for suffix in TAB_PATHS]
            cases += [("consultation", "/portal/chat?new=1", 200),
                      ("thread", f"/portal/chat/{thread}", 200)]
            self.matrix(patient, "Patient", self.site, cases)
            self.chat_states(patient, thread)
            patient.set_viewport_size({"width": 390, "height": 780})
            date, request_path = self.visit(patient)
            with self.context() as admin_context:
                admin = admin_context.new_page()
                self.admin(admin)
                self.setup_profiles(admin)
            for role in ROLES:
                with self.context() as staff_context:
                    staff = staff_context.new_page()
                    if role == "Superadmin":
                        self.admin(staff)
                    else:
                        sign_in(staff, self.staff, "demo-" + role.lower(), "bita-demo-" + role.lower())
                        staff.wait_for_url(self.staff + "/en")
                    if role in ("Doctor", "Superadmin"):
                        staff.get_by_role("searchbox", name="Name or mobile number").fill(MOBILE)
                        staff.get_by_role("button", name="Search", exact=True).click()
                        record = staff.get_by_role("link", name=f"Demo Patient {MOBILE}")
                    else:
                        staff.goto(f"{self.staff}/en/chat/{thread}")
                        record = staff.get_by_role("link", name="Patient record")
                    expect(record).to_be_visible()
                    record_path = record.get_attribute("href").removeprefix("/en")
                    staff_cases = [(suffix[1:] or "dashboard", suffix, 200) for suffix in TAB_PATHS]
                    thread_case = ("thread-denied", f"/chat/{thread}", 404) if role == "Superadmin" else (
                        "thread", f"/chat/{thread}", 200)
                    staff_cases += [thread_case, ("patient-record", record_path, 200)]
                    staff_cases += [(f"calendar-{view}", f"/calendar?view={view}&date={date}", 200)
                                    for view in ("day", "week", "month", "list")]
                    self.matrix(staff, role, self.staff, staff_cases)
                    if role == "Doctor":
                        self.staff_interactions(staff, thread)
            submitted = [("submitted-requests", "/portal/requests", 200)]
            if request_path:
                submitted.append(("request-detail", request_path, 200))
            self.matrix(patient, "Patient", self.site, submitted)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--site-origin", required=True)
    parser.add_argument("--staff-origin", required=True)
    parser.add_argument("--chromium", required=True)
    parser.add_argument("--output", type=Path, required=True)
    parser.add_argument("--strict", action="store_true", help="Enforce repaired layout and navigation")
    args = parser.parse_args()
    args.site_origin = local_origin(args.site_origin, "bita.localhost")
    args.staff_origin = local_origin(args.staff_origin, "panel.bita.localhost")
    args.output.mkdir(parents=True, exist_ok=True)
    with sync_playwright() as playwright, playwright.chromium.launch(executable_path=args.chromium) as browser:
        audit = Audit(browser, args)
        try:
            audit.run()
        finally:
            (args.output / "matrix.json").write_text(json.dumps(audit.rows, ensure_ascii=False, indent=2))
            (args.output / "interactions.json").write_text(json.dumps(audit.interactions, indent=2))
            print(f"{len(audit.rows)} captures, {len(audit.interactions)} interactions")


if __name__ == "__main__":
    main()
