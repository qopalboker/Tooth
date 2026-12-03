#!/usr/bin/env python3
"""Exercise the standard build with controlled ArCaptcha and API responses."""
import argparse
from base64 import b64decode
from contextlib import ExitStack
from datetime import datetime, timedelta, timezone
from pathlib import Path
from tempfile import TemporaryDirectory

from playwright.sync_api import expect, sync_playwright

from foundation_browser import launch


API = "/api/v1/public/consultation-drafts"
WIDGET = "https://nwidget.arcaptcha.ir/1/api.js"
COPY = {
    "en": ("First name", "Last name", "Mobile number", "Concern type", "Review form",
           "Confirm and continue to CAPTCHA", "Solve CAPTCHA", "Send verification code", "SMS verification code",
           "Verify code", "Remove", "Cancel", "Start again", "Your entries and attachments were cleared"),
    "fa": ("نام", "نام خانوادگی", "شماره موبایل", "نوع مشکل", "بازبینی فرم", "تأیید و ادامه به کپچا", "Solve CAPTCHA",
           "ارسال کد تأیید", "کد تأیید پیامکی", "تأیید کد", "حذف", "انصراف", "شروع دوباره", "اطلاعات و پیوست‌ها پاک شدند"),
}
TOOTH_COPY = {
    "en": ("Permanent teeth", "I don't know which tooth is causing the problem", "Edit form"),
    "fa": ("دندان‌های دائمی", "نمی‌دانم کدام دندان مشکل دارد", "ویرایش فرم"),
}
PNG = b64decode("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAIAAACQd1PeAAAADElEQVR4nGNQCjAFAAE/AKjVnUqoAAAAAElFTkSuQmCC")


def exercise(context, origin, locale, folder):
    first, last, mobile, issue, review, confirm, captcha, send, otp, verify, remove, cancel, restart, cleared = COPY[locale]
    teeth, unknown_tooth, edit = TOOTH_COPY[locale]
    page = context.new_page()
    calls = []
    submissions = []
    linked = []
    widget_requests = []
    conversation = "10000000-0000-4000-8000-000000000001"
    external = []
    errors = []
    page.on("pageerror", lambda error: errors.append(str(error)))

    def intercept(route):
        url = route.request.url
        if url == WIDGET:
            widget_requests.append(url)
            route.fulfill(content_type="application/javascript", body="""
                window.arcaptcha = { render(container, options) {
                    if (options.site_key !== "synthetic-public-site-key" ||
                        options.lang !== document.documentElement.lang) throw new Error("widget options");
                    window.widgetRenders = (window.widgetRenders ?? 0) + 1;
                    const button = document.createElement("button");
                    button.type = "button";
                    button.textContent = "Solve CAPTCHA";
                    button.onclick = () => options.callback(window.widgetRenders === 1 ? "rejected" : "fixture");
                    container.append(button);
                    return window.widgetRenders;
                }};
            """)
        elif not url.startswith(origin + "/"):
            external.append(url)
            route.abort()
        elif url.startswith(origin + API):
            action = url.removeprefix(origin + API)
            body = route.request.post_data_json
            headers = route.request.headers
            calls.append((action, body))
            assert headers["content-type"] == "application/json" and headers["idempotency-key"]
            if action:
                assert headers["x-draft-token"] == "fixture-credential"
            if action == "":
                assert body == {}
                route.fulfill(status=201, json={"draft_id": "fixture", "draft_credential": "fixture-credential", "version": 1})
            elif action == "/fixture/captcha":
                previous_attempts = sum(step == action for step, _ in calls)
                expected_token = "rejected" if previous_attempts == 1 else "fixture"
                assert body == {"confirmed": True, "version": 1, "mobile": "09000000016", "captcha_token": expected_token}
                if expected_token == "rejected":
                    route.fulfill(status=422, json={"error": {"code": "captcha_invalid"}})
                else:
                    route.fulfill(json={})
            elif action == "/fixture/otp":
                assert body == {"mobile": "09000000016"}
                expires = datetime.now(timezone.utc) + timedelta(minutes=2)
                route.fulfill(status=202, json={"challenge_id": "fixture-code", "expires_at": expires.isoformat()})
            elif action == "/fixture/complete":
                assert body == {"challenge_id": "fixture-code", "otp": "428031", "mobile": "09000000016",
                                "first_name": "Fixture", "last_name": "Patient"}
                route.fulfill(json={"patient": {}})
            else:
                raise AssertionError(action)
        elif url == origin + "/api/v1/patient/me":
            assert calls[-1][0] == "/fixture/complete"
            route.fulfill(json={"csrf_token": "fixture-csrf"})
        elif url == origin + "/api/v1/patient/consultations":
            assert calls[-1][0] == "/fixture/complete"
            assert route.request.headers["x-csrf-token"] == "fixture-csrf"
            body = route.request.post_data_json
            assert body == {"tooth_selection": "unknown", "tooth_ids": [], "issue_type": "tooth_pain",
                            "description": "", "consent_version": "consultation-v1", "consent_locale": "en",
                            "consented": True}
            key = route.request.headers["idempotency-key"]
            submissions.append(key)
            if len(submissions) == 2:
                route.fulfill(status=503, json={"error": {"code": "upstream_unavailable"}})
            else:
                if len(submissions) == 3:
                    assert key == submissions[1]
                route.fulfill(status=201, json={"outcome": "created", "conversation_id": conversation})
        elif url == f"{origin}/api/v1/patient/conversations/{conversation}/uploads":
            assert calls[-1][0] == "/fixture/complete"
            body = route.request.post_data_json
            if body["filename"] == "replacement.png":
                route.fulfill(json={"upload_id": "synthetic-png-id", "state": "pending"})
            else:
                assert body["filename"] == "max-size.bin" and body["byte_size"] == 50_000_000
                route.fulfill(status=415, json={"error": {"code": "unsupported_media"}})
        elif url == origin + "/api/v1/patient/uploads/synthetic-png-id/content":
            assert route.request.method == "PUT"
            assert route.request.post_data_buffer == PNG
            route.fulfill(status=202, json={"state": "ready"})
        elif url == f"{origin}/api/v1/patient/conversations/{conversation}/initial-attachments":
            assert calls[-1][0] == "/fixture/complete"
            assert route.request.headers["idempotency-key"] == submissions[-1]
            assert route.request.post_data_json == {"attachment_ids": ["synthetic-png-id"]}
            linked.append(True)
            route.fulfill(json={"attachments": []})
        elif url == f"{origin}/{locale}/portal/chat/{conversation}":
            route.fulfill(content_type="text/html", body="<h1>Synthetic conversation destination</h1>")
        else:
            assert route.request.method == "GET"
            route.continue_()

    page.route("**/*", intercept)
    page.clock.install()
    assert page.goto(f"{origin}/{locale}/consultation").ok
    page.evaluate("""() => {
      const revoke = URL.revokeObjectURL.bind(URL);
      window.releasedPreviews = [];
      URL.revokeObjectURL = (url) => { window.releasedPreviews.push(url); revoke(url); };
    }""")
    image = {"name": "fixture.png", "mimeType": "image/png", "buffer": PNG}
    files = page.locator('input[type="file"]')
    files.set_input_files(image)
    preview = page.locator('img[src^="blob:"]')
    expect(preview).to_have_count(1)
    page.wait_for_function('document.querySelector("img[src^=blob]").naturalWidth === 1')
    page.get_by_role("button", name=remove, exact=True).click()
    expect(preview).to_have_count(0)
    assert page.evaluate("window.releasedPreviews.length") == 1
    files.set_input_files({**image, "name": "replacement.png"})
    expect(page.get_by_text("replacement.png")).to_be_visible()
    alert = page.locator('form [role="alert"]')
    files.set_input_files([{"name": f"part-{i}.png", "mimeType": "image/png", "buffer": PNG} for i in range(10)])
    expect(alert).to_be_visible()
    expect(preview).to_have_count(1)
    limit_file = folder / "max-size.bin"
    with limit_file.open("wb") as handle:
        handle.truncate(50_000_000)
    files.set_input_files(limit_file)
    expect(page.get_by_text(limit_file.name)).to_be_visible()
    expect(alert).to_have_count(0)
    too_large = folder / "large.bin"
    with too_large.open("wb") as handle:
        handle.truncate(50_000_001)
    files.set_input_files(too_large)
    expect(alert).to_be_visible()
    expect(page.get_by_text(too_large.name)).to_have_count(0)
    page.get_by_label(first, exact=True).fill("Fixture")
    page.get_by_label(last, exact=True).fill("Patient")
    page.get_by_label(mobile, exact=True).fill("09000000016")
    page.get_by_label(issue, exact=True).select_option("tooth_pain")
    tooth_group = page.get_by_role("group", name=teeth)
    options = tooth_group.get_by_role("checkbox")
    permanent_codes = [str(quadrant * 10 + position) for quadrant in range(1, 5) for position in range(1, 9)]
    expect(options).to_have_count(len(permanent_codes) + 1)
    for code in permanent_codes:
        expect(tooth_group.get_by_role("checkbox", name=code, exact=True)).to_be_enabled()
    unknown = tooth_group.get_by_role("checkbox", name=unknown_tooth, exact=True)
    tooth = tooth_group.get_by_role("checkbox", name="11", exact=True)
    consent = page.locator('[data-consent-version="consultation-v1"]')
    page.get_by_role("button", name=review).click()
    expect(alert).to_be_visible()
    expect(consent).to_have_count(0)
    tooth.check()
    unknown.press("Space")
    expect(unknown).to_be_checked()
    expect(tooth).not_to_be_checked()
    expect(tooth).to_be_disabled()
    expect(tooth_group.locator("input:checked")).to_have_count(1)
    expect(tooth_group.locator("input:disabled")).to_have_count(len(permanent_codes))
    page.get_by_role("button", name=review).click()
    expect(page.locator("dd").filter(has_text=unknown_tooth)).to_be_visible()
    assert page.evaluate("document.documentElement.scrollWidth === window.innerWidth")
    page.get_by_role("button", name=edit).click()
    expect(unknown).to_be_checked()
    unknown.uncheck()
    expect(tooth).to_be_enabled()
    expect(tooth).not_to_be_checked()
    if locale == "fa":
        tooth_group.get_by_role("checkbox", name="21", exact=True).check()
        tooth.check()
    else:
        unknown.check()
    page.get_by_role("button", name=review).click()
    expect(page.locator("dd").filter(has_text="11, 21" if locale == "fa" else unknown_tooth)).to_be_visible()
    expect(consent).not_to_be_checked()
    page.get_by_role("button", name=confirm).click()
    expect(page.get_by_role("button", name=captcha)).to_have_count(0)
    assert calls == widget_requests == []
    assert context.cookies() == []
    assert page.evaluate("localStorage.length + sessionStorage.length") == 0
    assert page.evaluate("indexedDB.databases().then((items) => items.length)") == 0
    consent.check()
    page.get_by_role("button", name=confirm).click()
    send_button = page.get_by_role("button", name=send)
    expect(send_button).to_be_disabled()
    page.get_by_role("button", name=captcha).click()
    send_button.click()
    expect(alert).to_be_visible()
    expect(send_button).to_be_disabled()
    assert [action for action, _ in calls] == ["", "/fixture/captcha"]
    page.get_by_role("button", name=captcha).click()
    page.get_by_role("button", name=send).click()
    page.get_by_label(otp).fill("428031")
    assert [action for action, _ in calls] == ["", "/fixture/captcha", "", "/fixture/captcha", "/fixture/otp"]
    if locale == "en":
        page.get_by_role("button", name=verify).click()
        expect(alert).to_contain_text("The attachment type, contents or size were rejected")
        assert calls[-1][0] == "/fixture/complete"
        assert len(submissions) == 1
        page.get_by_role("button", name=cancel).click()
        expect(page.get_by_role("status")).to_contain_text(cleared)
    else:
        page.clock.fast_forward(121_000)
        expect(page.get_by_role("status")).to_contain_text(cleared)
        assert len(calls) == 5
    assert page.evaluate("window.releasedPreviews.length") == 2

    page.get_by_role("button", name=restart).click()
    expect(page.get_by_label(first, exact=True)).to_have_value("")
    expect(unknown).not_to_be_checked()
    expect(tooth).not_to_be_checked()
    files.set_input_files(image)
    page.get_by_role("button", name=cancel).click()
    expect(page.get_by_role("status")).to_contain_text(cleared)
    assert page.evaluate("window.releasedPreviews.length") == 3
    page.get_by_role("button", name=restart).click()
    files.set_input_files(image)
    page.clock.fast_forward(15 * 60_000 + 1)
    expect(page.get_by_role("status")).to_contain_text(cleared)
    assert page.evaluate("window.releasedPreviews.length") == 4
    if locale == "en":
        page.clock.set_system_time(datetime.now(timezone.utc))
        page.get_by_role("button", name=restart).click()
        files.set_input_files({**image, "name": "replacement.png"})
        page.get_by_label(first, exact=True).fill("Fixture")
        page.get_by_label(last, exact=True).fill("Patient")
        page.get_by_label(mobile, exact=True).fill("09000000016")
        page.get_by_label(issue, exact=True).select_option("tooth_pain")
        unknown.check()
        page.get_by_role("button", name=review).click()
        consent.check()
        page.get_by_role("button", name=confirm).click()
        page.get_by_role("button", name=captcha).click()
        page.get_by_role("button", name=send).click()
        page.get_by_label(otp).fill("428031")
        page.get_by_role("button", name=verify).click()
        expect(alert).to_be_visible()
        assert len(submissions) == 2
        page.get_by_role("button", name="Submit consultation").click()
        expect(page).to_have_url(f"{origin}/en/portal/chat/{conversation}")
        assert len(submissions) == 3
        assert linked == [True]
    assert not external and not errors, (external, errors)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--node", type=Path, required=True)
    parser.add_argument("--chromium", type=Path, required=True)
    args = parser.parse_args()
    with ExitStack() as cleanup:
        folder = Path(cleanup.enter_context(TemporaryDirectory()))
        origin = launch(Path(__file__).resolve().parents[2], "site", "127.0.0.1", 3305, args.node, cleanup,
                        {"BITA_ARCAPTCHA_SITE_KEY": "synthetic-public-site-key"})
        playwright = cleanup.enter_context(sync_playwright())
        browser = playwright.chromium.launch(executable_path=args.chromium)
        cleanup.callback(browser.close)
        for locale in COPY:
            with browser.new_context(viewport={"width": 390, "height": 844}) as context:
                exercise(context, origin, locale, folder)
                print(f"PASS standard build consultation {locale}", flush=True)


if __name__ == "__main__":
    main()
