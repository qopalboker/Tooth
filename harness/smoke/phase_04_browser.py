#!/usr/bin/env python3
"""Exercise OTP, private consultation attachments, and the staff inbox on a fixture stack."""
import argparse
import json
import os
from pathlib import Path
import re
from urllib.parse import urlsplit

from playwright.sync_api import expect, sync_playwright

from consultation_browser import COPY, PNG, TOOTH_COPY, WIDGET
from phase_02_browser import create_doctor, local_origin, login_staff


def fill_form(page, locale, mobile=None, attach=True):
    first, last, mobile_label, issue, review, *_ = COPY[locale]
    if mobile:
        page.get_by_label(first, exact=True).fill("Synthetic")
        page.get_by_label(last, exact=True).fill("Patient")
        page.get_by_label(mobile_label, exact=True).fill(mobile)
    page.get_by_label(issue, exact=True).select_option("tooth_pain")
    page.get_by_label(TOOTH_COPY[locale][1], exact=True).check()
    if attach:
        page.locator('input[type="file"]').set_input_files({
            "name": f"synthetic-{locale}.png", "mimeType": "image/png", "buffer": PNG,
        })
    page.get_by_role("button", name=review).click()
    page.locator('[data-consent-version="consultation-v1"]').check()


def submit_landing(page, site, locale, mobile, code, captcha_token, attach=True):
    _, _, _, _, _, confirm, captcha, send, otp, verify, *_ = COPY[locale]
    consultation_calls = []
    failed_uploads = []

    def watch(request):
        path = urlsplit(request.url).path
        if request.method != "GET" and path.startswith("/api/v1/"):
            consultation_calls.append((request.method, path))

    page.on("request", watch)
    page.route(WIDGET, lambda route: route.fulfill(content_type="application/javascript", body="""
        window.arcaptcha = { render(container, options) {
            const button = document.createElement("button");
            button.type = "button";
            button.textContent = "Solve CAPTCHA";
            button.onclick = () => options.callback(%s);
            container.append(button);
            return 1;
        }};
    """ % json.dumps(captcha_token)))
    assert page.goto(f"{site}/{locale}/consultation").ok
    fill_form(page, locale, mobile, attach)
    assert consultation_calls == []
    page.get_by_role("button", name=confirm).click()
    page.get_by_role("button", name=captcha).click()
    with page.expect_response(lambda response: urlsplit(response.url).path.endswith("/otp")) as otp_response:
        page.get_by_role("button", name=send).click()
    assert otp_response.value.ok, otp_response.value.status
    page.get_by_label(otp).fill(code)
    assert not any(path.startswith("/api/v1/patient/") for _, path in consultation_calls)

    if locale == "en" and attach:
        def fail_first_upload(route):
            if not failed_uploads:
                failed_uploads.append(urlsplit(route.request.url).path)
                route.abort()
            else:
                assert urlsplit(route.request.url).path == failed_uploads[0]
                route.continue_()
        page.route("**/api/v1/patient/uploads/*/content", fail_first_upload)

    page.get_by_role("button", name=verify).click()
    if locale == "en" and attach:
        expect(page.locator('form [role="alert"]')).to_have_text("This step failed. Try again.")
        page.get_by_role("button", name="Submit consultation").click()
    expect(page).to_have_url(re.compile(r"/portal/chat/[a-f0-9-]{36}$"))
    img = page.locator('img[src*="/api/v1/patient/attachments/"]')
    if not attach:
        expect(img).to_have_count(0)
        assert consultation_calls[-1][1] == "/api/v1/patient/consultations"
        return page.url.rsplit("/", 1)[-1], None
    expect(img).to_have_count(1)
    page.wait_for_function(
        """() => document.querySelector('img[src*="/api/v1/patient/attachments/"]')?.naturalWidth === 1"""
    )
    path = img.get_attribute("src")
    assert page.context.request.get(site + path).body() == PNG
    assert consultation_calls[-1][1].endswith("/initial-attachments")
    assert sum(path.endswith("/complete") for _, path in consultation_calls) == 1
    assert page.evaluate("indexedDB.databases().then((items) => items.length)") == 0
    assert page.evaluate("localStorage.length + sessionStorage.length") == 0

    conversation = page.url.rsplit("/", 1)[-1]
    if locale == "en":
        assert page.goto(f"{site}/en/portal/chat?new=1").ok
        fill_form(page, locale)
        prior_uploads = sum(method == "PUT" for method, _ in consultation_calls)
        page.get_by_role("button", name="Submit consultation").click()
        expect(page).to_have_url(f"{site}/en/portal/chat/{conversation}")
        expect(page.locator('img[src*="/api/v1/patient/attachments/"]')).to_have_count(1)
        assert sum(method == "PUT" for method, _ in consultation_calls) == prior_uploads
    return conversation, path


def exercise_doctor(page, staff_origin, conversation, expected_filename, doctor):
    assert page.goto(f"{staff_origin}/en/chat").ok
    expect(page.get_by_role("heading", level=1)).to_have_text("Chat")
    link = page.locator("main").locator(f'a[href="/en/chat/{conversation}"]')
    expect(link).to_be_visible()
    link.click()
    expect(page.get_by_role("heading", name="Consultation attachments")).to_be_visible()
    expect(page.get_by_role("link", name=expected_filename)).to_be_visible()
    select = page.get_by_label("Primary assignee")
    candidate = select.locator("option").filter(has_text=f"{doctor} · Doctor")
    expect(candidate).to_have_count(1)
    select.select_option(candidate.get_attribute("value"))
    page.get_by_role("button", name="Save assignee").click()
    expect(page.get_by_text(f"Primary assignee · {doctor}", exact=True)).to_be_visible()
    nav = page.locator("nav.panel-tabs")
    badge = nav.locator('a[href="/en/chat"] span')
    expect(badge).to_be_visible()
    before = int(badge.inner_text())
    page.get_by_role("button", name="Mark as read").click()
    expect(page.get_by_role("button", name="Mark as read")).to_have_count(0)
    if before == 1:
        expect(badge).to_have_count(0)
    else:
        expect(badge).to_have_text(str(before - 1))
    page.get_by_role("link", name="Patient record").click()
    expect(page.get_by_role("heading", name="Patient files")).to_be_visible()
    expect(page.get_by_role("link", name=expected_filename)).to_be_visible()
    expect(page.get_by_text(f"Primary assignee · {doctor}", exact=True)).to_be_visible()
    page.get_by_role("link", name="Open conversation", exact=True).click()


def track_commands(page):
    frames = []

    def observe(socket):
        if socket.url.endswith("/ws"):
            socket.on("framesent", lambda payload: frames.append(json.loads(payload)))

    page.on("websocket", observe)
    return frames


def exercise_live_chat(patient, doctor, patient_frames, doctor_frames, locale):
    expect(patient.locator('[data-live-state="ready"]')).to_have_count(1)
    expect(doctor.locator('[data-live-state="ready"]')).to_have_count(1)
    draft, send = ("متن پیام", "ارسال پیام") if locale == "fa" else ("Message", "Send message")
    message = "Synthetic patient message through WebSocket"
    patient.get_by_label(draft, exact=True).fill(message)
    patient.get_by_role("button", name=send, exact=True).click()
    expect(doctor.get_by_text(message, exact=True)).to_be_visible()
    assert any(frame["type"] == "message.send" for frame in patient_frames)

    patient.context.set_offline(True)
    patient.evaluate("window.dispatchEvent(new Event('offline'))")
    expect(patient.get_by_text("در حال اتصال دوباره…" if locale == "fa" else "Reconnecting…")).to_be_visible()
    reply = "Synthetic staff reply during patient disconnect"
    doctor.get_by_label("Message", exact=True).fill(reply)
    doctor.get_by_role("button", name="Send message", exact=True).click()
    expect(doctor.get_by_text(reply, exact=True)).to_be_visible()
    assert any(frame["type"] == "message.send" for frame in doctor_frames)
    patient.context.set_offline(False)
    patient.evaluate("window.dispatchEvent(new Event('online'))")
    expect(patient.get_by_text(reply, exact=True)).to_have_count(1)
    assert patient.evaluate("document.documentElement.scrollWidth === window.innerWidth")


def generate_video(page):
    return bytes(page.evaluate("""async () => {
      const canvas = document.createElement('canvas');
      canvas.width = canvas.height = 64;
      const frame = canvas.getContext('2d');
      const stream = canvas.captureStream(15);
      const recorder = new MediaRecorder(stream, {mimeType: 'video/webm;codecs=vp8'});
      const pieces = [];
      const stopped = new Promise((resolve) => recorder.onstop = resolve);
      recorder.ondataavailable = ({data}) => pieces.push(data);
      recorder.start();
      for (let i = 0; i < 10; i++) {
        frame.fillStyle = i % 2 ? '#eeffee' : '#226633';
        frame.fillRect(0, 0, 64, 64);
        await new Promise(resolve => setTimeout(resolve, 70));
      }
      recorder.stop();
      await stopped;
      stream.getTracks().forEach(track => track.stop());
      const result = await new Blob(pieces, {type: 'video/webm'}).arrayBuffer();
      return Array.from(new Uint8Array(result));
    }"""))


def exercise_message_media(patient, doctor, patient_frames, locale):
    thread = patient.locator('[data-live-state="ready"]')
    files = thread.locator('input[type="file"]')
    send = "ارسال پیام" if locale == "fa" else "Send message"
    count = "هر پیام حداکثر ۱۰ پیوست دارد." if locale == "fa" else "You can attach up to 10 files per message."
    size = "حجم هر فایل باید حداکثر ۵۰ مگابایت و بیشتر از صفر باشد." if locale == "fa" else "Each file must be larger than zero and at most 50 MB."
    unsupported = "نوع فایل پشتیبانی نمی‌شود." if locale == "fa" else "This file format is unsupported."
    failed = "آپلود کامل نشد. برای تلاش دوباره پیام را ارسال کنید." if locale == "fa" else "Upload was interrupted. Send the message again to retry."
    files.set_input_files([{"name": f"count-{i}.png", "mimeType": "image/png", "buffer": PNG} for i in range(11)])
    expect(thread.get_by_text(count, exact=True)).to_be_visible()
    files.evaluate("""input => {
      const selection = new DataTransfer();
      selection.items.add(new File([new Uint8Array(50_000_001)], 'size.png', {type: 'image/png'}));
      input.files = selection.files;
      input.dispatchEvent(new Event('change', {bubbles: true}));
    }""")
    expect(thread.get_by_text(size, exact=True)).to_be_visible()
    files.set_input_files({"name": "other.txt", "mimeType": "text/plain", "buffer": b"synthetic"})
    expect(thread.get_by_text(unsupported, exact=True)).to_be_visible()

    calls = []

    def interrupt(route):
        calls.append(urlsplit(route.request.url).path)
        if len(calls) == 1:
            assert thread.locator("progress").count() == 2
            route.abort()
        else:
            route.continue_()

    patient.route("**/api/v1/patient/uploads/*/content", interrupt)
    clip = generate_video(patient)
    files.set_input_files([
        {"name": "synthetic-clip.webm", "mimeType": "video/webm", "buffer": clip},
        {"name": "synthetic-message-photo.png", "mimeType": "image/png", "buffer": PNG},
    ])
    expect(thread.locator('video[src^="blob:"]')).to_be_visible()
    assert calls == []
    thread.get_by_role("button", name=send, exact=True).click()
    expect(thread.get_by_text(failed, exact=True)).to_be_visible()
    thread.get_by_role("button", name=send, exact=True).click()
    expect(doctor.get_by_role("link", name="synthetic-message-photo.png")).to_be_visible()
    expect(patient.get_by_role("link", name="synthetic-clip.webm")).to_have_count(1)
    assert len(calls) == 3 and calls[0] == calls[1] and calls[1] != calls[2]
    sent = [frame["data"] for frame in patient_frames
            if frame["type"] == "message.send" and frame["data"].get("attachment_ids")]
    assert len(sent) == 1
    assert set(sent[0]) == {"client_message_id", "body", "attachment_ids"}
    assert sent[0]["body"] == ""
    assert len(sent[0]["attachment_ids"]) == 2
    assert all(re.fullmatch(r"[a-f0-9-]{36}", item) for item in sent[0]["attachment_ids"])
    video = doctor.locator('video[src*="/api/v1/staff/attachments/"]')
    expect(video).to_be_visible()
    video.evaluate("element => { element.muted = true; return element.play(); }")
    doctor.wait_for_function(
        """() => document.querySelector('video[src*="/api/v1/staff/attachments/"]')?.currentTime > 0"""
    )
    assert patient.evaluate("document.documentElement.scrollWidth === window.innerWidth")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--chromium", type=Path, required=True)
    parser.add_argument("--locale", choices=("en", "fa"), required=True)
    parser.add_argument("--site-origin", required=True)
    parser.add_argument("--staff-origin", required=True)
    parser.add_argument("--without-file", action="store_true")
    args = parser.parse_args()
    try:
        site = local_origin(args.site_origin, "bita.localhost")
        staff = local_origin(args.staff_origin, "panel.bita.localhost")
    except ValueError as err:
        parser.error(str(err))
    number = os.environ.get("BITA_SMOKE_PATIENT_MOBILE", "")
    code = os.environ.get("BITA_TEST_OTP", "")
    captcha = os.environ.get("BITA_TEST_CAPTCHA", "")
    admin = os.environ.get("BITA_SMOKE_STAFF_USERNAME", "")
    password = os.environ.get("BITA_SMOKE_STAFF_PASSWORD", "")
    if not re.fullmatch(r"0900000[0-9]{4}", number) or not re.fullmatch(r"[0-9]{6}", code) or not all((captcha, admin, password)):
        parser.error("Provide fresh synthetic staff fixtures, a fresh synthetic mobile, fixture CAPTCHA and OTP")

    with sync_playwright() as playwright:
        browser = playwright.chromium.launch(executable_path=args.chromium)
        admin_page = browser.new_page()
        login_staff(admin_page, staff, admin, password)
        doctor, doctor_password = create_doctor(admin_page)
        admin_page.close()
        doctor_page = browser.new_page(viewport={"width": 390, "height": 900})
        doctor_frames = track_commands(doctor_page)
        login_staff(doctor_page, staff, doctor, doctor_password)

        page = browser.new_page(viewport={"width": 360, "height": 900})
        patient_frames = track_commands(page)
        conversation, path = submit_landing(page, site, args.locale, number, code, captcha, not args.without_file)
        assert page.evaluate("document.documentElement.scrollWidth === window.innerWidth")
        if args.without_file:
            assert doctor_page.goto(f"{staff}/en/chat/{conversation}").ok
            expect(doctor_page.get_by_role("heading", name="Tooth pain")).to_be_visible()
            print(f"PASS {args.locale}: public OTP consultation without an attachment is visible to staff", flush=True)
            browser.close()
            return
        stranger = browser.new_context()
        assert stranger.request.get(site + path).status == 401
        stranger.close()
        exercise_doctor(doctor_page, staff, conversation, f"synthetic-{args.locale}.png", doctor)
        exercise_live_chat(page, doctor_page, patient_frames, doctor_frames, args.locale)
        exercise_message_media(page, doctor_page, patient_frames, args.locale)
        print(f"PASS {args.locale}: OTP, assignment, live chat, reconnect, private image/video and upload retry", flush=True)
        browser.close()


if __name__ == "__main__":
    main()
