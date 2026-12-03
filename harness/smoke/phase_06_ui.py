"""Check responsive public pages and collect a local navigation performance baseline."""
import argparse
import json
import os
import re
import secrets
from pathlib import Path
from statistics import median

from playwright.sync_api import expect, sync_playwright

from phase_02_browser import local_origin, login_patient, login_staff
from phase_03_browser import check_crawler_routes, exercise

WEB_VITAL_PROBE = """
(() => {
    const results = { lcp_ms: null, cls: null };
    const types = PerformanceObserver.supportedEntryTypes;
    if (types.includes('largest-contentful-paint')) {
      new PerformanceObserver(list => {
        for (const entry of list.getEntries()) results.lcp_ms = entry.startTime;
      }).observe({type: 'largest-contentful-paint', buffered: true});
    }
    if (types.includes('layout-shift')) {
      results.cls = 0;
      let first = 0;
      let last = 0;
      let windowValue = 0;
      new PerformanceObserver(list => {
        for (const entry of list.getEntries()) {
          if (entry.hadRecentInput) continue;
          if (!windowValue || entry.startTime - last >= 1000 || entry.startTime - first >= 5000) {
            first = entry.startTime;
            windowValue = 0;
          }
          windowValue += entry.value;
          last = entry.startTime;
          results.cls = Math.max(results.cls, windowValue);
        }
      }).observe({type: 'layout-shift', buffered: true});
    }
    window.bitaLocalVitals = results;
})()
"""


def baseline(browser, origin):
    for locale in ("fa", "en"):
        for width in (320, 1440):
            samples = []
            for _ in range(3):
                with browser.new_context(viewport={"width": width, "height": 900}, reduced_motion="reduce") as context:
                    context.add_init_script(WEB_VITAL_PROBE)
                    page = context.new_page()
                    response = page.goto(f"{origin}/{locale}", wait_until="networkidle")
                    assert response and response.ok
                    samples.append(page.evaluate("""() => ({
                      ...window.bitaLocalVitals,
                      ttfb_ms: performance.getEntriesByType('navigation')[0].responseStart,
                    })"""))
            result = {}
            for key in samples[0]:
                measurements = [item[key] for item in samples if item[key] is not None]
                result[key] = round(median(measurements), 3) if measurements else None
            print(json.dumps({"locale": locale, "width": width, "samples": len(samples), **result}), flush=True)



def exercise_panels(browser, site_origin, staff_origin):
    mobile = os.environ.get("BITA_SMOKE_PATIENT_MOBILE", "")
    code = os.environ.get("BITA_TEST_OTP", "")
    staff_name = os.environ.get("BITA_SMOKE_STAFF_USERNAME", "")
    staff_password = os.environ.get("BITA_SMOKE_STAFF_PASSWORD", "")
    if not re.fullmatch(r"0900000[0-9]{4}", mobile) or not re.fullmatch(r"[0-9]{6}", code) or not all((staff_name, staff_password)):
        raise ValueError("Provide credentials for disposable synthetic accounts")

    with (
        browser.new_context(reduced_motion="reduce") as patient_context,
        browser.new_context(reduced_motion="reduce") as staff_context,
    ):
        patient = patient_context.new_page()
        staff = staff_context.new_page()
        login_patient(patient, site_origin, mobile, code)
        login_staff(staff, staff_origin, staff_name, staff_password)
        assignee = "qa-viewport-" + secrets.token_hex(18)
        created = staff.evaluate("""async input => {
          const me = await fetch('/api/v1/staff/me').then(r => r.json());
          const response = await fetch('/api/v1/staff/accounts', {
            method: 'POST',
            headers: { 'Content-Type': 'application/json', 'X-CSRF-Token': me.csrf_token },
            body: JSON.stringify({ ...input, role: 'doctor' }),
          });
          return response.status;
        }""", {"username": assignee, "password": secrets.token_urlsafe(24)})
        assert created == 201
        for width in (320, 768, 1440):
            for page, origin, realm in ((patient, site_origin, "/portal"), (staff, staff_origin, "")):
                page.set_viewport_size({"width": width, "height": 900})
                for locale in ("en", "fa"):
                    for tab in ("", "/chat", "/requests", "/settings"):
                        response = page.goto(f"{origin}/{locale}{realm}{tab}")
                        assert response and response.ok and "/login" not in page.url
                        expect(page.locator("html")).to_have_attribute("dir", "rtl" if locale == "fa" else "ltr")
                        tabs = page.locator("nav.panel-tabs a")
                        expect(tabs).to_have_count(4)
                        expect(page.locator("nav.panel-tabs [aria-current=page]")).to_have_count(1)
                        if not realm and tab == "/chat":
                            expect(page.locator("select option", has_text=assignee)).to_have_count(1)
                        scroll_width = page.evaluate("document.documentElement.scrollWidth")
                        assert scroll_width == width, (realm or "/staff", locale, tab or "/", width, scroll_width)
                        tabs.first.focus()
                        page.keyboard.press("Tab")
                        expect(tabs.nth(1)).to_be_focused()

        patient.goto(f"{site_origin}/en/portal/chat")
        conversation = patient.evaluate("""async () => {
          const me = await fetch('/api/v1/patient/me').then(r => r.json());
          const response = await fetch('/api/v1/patient/consultations', {
            method: 'POST',
            headers: { 'Content-Type': 'application/json', 'X-CSRF-Token': me.csrf_token,
              'Idempotency-Key': crypto.randomUUID() },
            body: JSON.stringify({ tooth_selection: 'unknown', tooth_ids: [], issue_type: 'tooth_pain',
              description: '', consented: true, consent_version: 'consultation-v1', consent_locale: 'en' }),
          });
          if (response.status !== 201) throw new Error('Synthetic consultation was not created');
          return (await response.json()).conversation_id;
        }""")
        patient.set_viewport_size({"width": 320, "height": 520})
        patient.goto(f"{site_origin}/en/portal/chat/{conversation}")
        field = patient.locator("textarea")
        expect(field).to_be_visible()
        field.focus()
        expect(field).to_be_focused()
        patient.keyboard.type("Synthetic keyboard test")
        expect(field).to_have_value("Synthetic keyboard test")
        assert patient.evaluate("document.documentElement.scrollWidth === window.innerWidth")
    print("PASS four tabs in both realms and locales at 320, 768 and 1440px; chat keyboard at 320x520", flush=True)

def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--browser", choices=("chromium", "firefox"), required=True)
    parser.add_argument("--executable", type=Path, required=True)
    parser.add_argument("--origin", required=True)
    parser.add_argument("--staff-origin", help="Exercise authenticated panels with synthetic accounts")
    args = parser.parse_args()
    origin = local_origin(args.origin, "bita.localhost")
    with sync_playwright() as playwright:
        browser = getattr(playwright, args.browser).launch(executable_path=args.executable)
        with browser.new_context() as context:
            check_crawler_routes(context, origin)
        for width in (320, 768, 1440):
            for locale in ("fa", "en"):
                with browser.new_context(viewport={"width": width, "height": 900}, reduced_motion="reduce") as context:
                    exercise(context, origin, locale, width)
                print(f"PASS {args.browser} {locale} {width}px", flush=True)
        baseline(browser, origin)
        if args.staff_origin:
            exercise_panels(browser, origin, local_origin(args.staff_origin, "panel.bita.localhost"))
        browser.close()


if __name__ == "__main__":
    main()
