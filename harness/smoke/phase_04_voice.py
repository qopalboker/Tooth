#!/usr/bin/env python3
"""Exercise voice messages in both panels on the disposable Phase 4 stack."""
import argparse
import base64
import os
from pathlib import Path
import re
import time
from urllib.parse import urlsplit

from playwright.sync_api import expect, sync_playwright

from phase_02_browser import create_doctor, local_origin, login_patient, login_staff
from phase_04_browser import track_commands


COPY = {
    "fa": ("ضبط پیام صوتی", "پایان ضبط", "لغو ضبط", "ارسال پیام", "حذف پیوست",
           "آپلود کامل نشد. برای تلاش دوباره پیام را ارسال کنید."),
    "en": ("Record voice message", "Stop recording", "Cancel recording", "Send message", "Remove attachment",
           "Upload was interrupted. Send the message again to retry."),
}


def start_recording(page, locale):
    start, stop, *_ = COPY[locale]
    page.get_by_role("button", name=start, exact=True).click()
    expect(page.get_by_role("button", name=stop, exact=True)).to_be_enabled()


def record(page, locale):
    start_recording(page, locale)
    page.wait_for_timeout(1450)
    page.get_by_role("button", name=COPY[locale][1], exact=True).click()
    expect(page.locator('audio[src^="blob:"]')).to_have_count(1)


def play(audio):
    expect(audio).to_be_visible()
    assert audio.evaluate("""async element => {
      element.muted = true;
      await element.play();
      await new Promise(resolve => setTimeout(resolve, 300));
      const played = element.currentTime > 0;
      element.pause();
      return played;
    }""")


def exercise_permission_and_limit(patient, context, site):
    cdp = context.new_cdp_session(patient)
    context_id = cdp.send("Target.getTargetInfo")["targetInfo"]["browserContextId"]
    permission = {"permission": {"name": "microphone"}, "origin": site, "browserContextId": context_id}
    cdp.send("Browser.setPermission", {**permission, "setting": "denied"})
    patient.get_by_role("button", name=COPY["fa"][0], exact=True).click()
    expect(patient.get_by_text("دسترسی به میکروفون داده نشد.", exact=True)).to_be_visible()
    cdp.send("Browser.setPermission", {**permission, "setting": "granted"})
    start_recording(patient, "fa")
    patient.get_by_role("button", name=COPY["fa"][2], exact=True).click()
    expect(patient.locator("audio")).to_have_count(0)
    patient.clock.install()
    start_recording(patient, "fa")
    patient.wait_for_timeout(450)
    patient.clock.fast_forward(300_000)
    expect(patient.get_by_role("button", name=COPY["fa"][0], exact=True)).to_be_visible()
    expect(patient.get_by_text("۰۵:۰۰", exact=True)).to_be_visible()
    patient.get_by_role("button", name=COPY["fa"][4], exact=True).click()
    expect(patient.locator("audio")).to_have_count(0)


def open_conversation(page, site):
    conversation = page.evaluate("""async () => {
      const me = await fetch('/api/v1/patient/me').then(response => response.json());
      const response = await fetch('/api/v1/patient/consultations', {
        method: 'POST',
        headers: {'Content-Type': 'application/json', 'X-CSRF-Token': me.csrf_token, 'Idempotency-Key': crypto.randomUUID()},
        body: JSON.stringify({tooth_selection: 'unknown', tooth_ids: [], issue_type: 'tooth_pain',
          consent_version: 'consultation-v1', consent_locale: 'fa', consented: true})
      });
      if (!response.ok) throw new Error('consultation status ' + response.status);
      return (await response.json()).conversation_id;
    }""")
    assert page.goto(f"{site}/fa/portal/chat/{conversation}").ok
    return conversation


def exercise_voice(patient, doctor, patient_frames, doctor_frames, site, staff, expect_aac, exercise_limit):
    expect(patient.locator('[data-live-state="ready"]')).to_have_count(1)
    expect(doctor.locator('[data-live-state="ready"]')).to_have_count(1)
    if exercise_limit:
        exercise_permission_and_limit(patient, patient.context, site)

    calls = []

    def interrupt(route):
        calls.append(urlsplit(route.request.url).path)
        if len(calls) == 1:
            route.abort()
        else:
            route.continue_()

    patient.route("**/api/v1/patient/uploads/*/content", interrupt)
    record(patient, "fa")
    expect(patient.get_by_text("۰۰:۰۱", exact=True)).to_be_visible()
    play(patient.locator('audio[src^="blob:"]'))
    assert calls == []
    patient.get_by_role("button", name=COPY["fa"][3], exact=True).click()
    expect(patient.get_by_text(COPY["fa"][5], exact=True)).to_be_visible()
    patient.get_by_role("button", name=COPY["fa"][3], exact=True).click()
    audio = doctor.locator('audio[src*="/api/v1/staff/attachments/"]')
    play(audio)
    assert calls[0] == calls[1] and len(calls) == 2
    filename = "voice-message.m4a" if expect_aac else "voice-message.webm"
    expected_type, alternate_type = ("audio/mp4", "audio/webm") if expect_aac else ("audio/webm", "audio/mp4")
    path = doctor.get_by_role("link", name=filename, exact=True).get_attribute("href")
    original = doctor.context.request.get(staff + path)
    assert original.ok and original.headers["content-type"] == expected_type
    for _ in range(10):
        alternate = doctor.context.request.get(staff + path + "?variant=playback")
        if alternate.ok:
            break
        assert alternate.status == 503
        time.sleep(0.5)
    assert alternate.ok and alternate.headers["content-type"] == alternate_type
    alt_played = audio.evaluate("""async (element, type) => {
      if (!element.canPlayType(type)) return false;
      const compatible = new Audio(element.src.split('?')[0] + '?variant=playback');
      compatible.muted = true;
      await compatible.play();
      await new Promise(resolve => setTimeout(resolve, 300));
      const played = compatible.currentTime > 0;
      compatible.pause();
      return played;
    }""", "audio/webm;codecs=opus" if expect_aac else "audio/mp4;codecs=mp4a.40.2")
    if exercise_limit or expect_aac:
        assert alt_played
    stranger = patient.context.browser.new_context()
    assert stranger.request.get(staff + path + "?variant=playback").status == 401
    stranger.close()

    patient.context.set_offline(True)
    patient.evaluate("window.dispatchEvent(new Event('offline'))")
    expect(patient.locator('[data-live-state="offline"]')).to_have_count(1)
    record(doctor, "en")
    doctor.get_by_role("button", name=COPY["en"][3], exact=True).click()
    expect(doctor.locator('audio[src*="/api/v1/staff/attachments/"]')).to_have_count(2)
    patient.context.set_offline(False)
    patient.evaluate("window.dispatchEvent(new Event('online'))")
    expect(patient.locator('[data-live-state="ready"]')).to_have_count(1)
    patient_audio = patient.locator('audio[src*="/api/v1/patient/attachments/"]')
    expect(patient_audio).to_have_count(2)
    play(patient_audio.last)
    for frames in (patient_frames, doctor_frames):
        sent = [frame["data"] for frame in frames if frame["type"] == "message.send"]
        assert len(sent) == 1 and set(sent[0]) == {"client_message_id", "body", "attachment_ids"}
        assert sent[0]["body"] == "" and len(sent[0]["attachment_ids"]) == 1
    assert patient.evaluate("document.documentElement.scrollWidth === window.innerWidth")
    return alt_played


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--browser", choices=("chromium", "firefox", "webkit"), required=True)
    parser.add_argument("--executable", type=Path)
    parser.add_argument("--headed", action="store_true")
    parser.add_argument("--aac-fallback", action="store_true")
    parser.add_argument("--aac-fixture", type=Path, help="Use a synthetic AAC recording for the fallback capability test")
    parser.add_argument("--site-origin", required=True)
    parser.add_argument("--staff-origin", required=True)
    args = parser.parse_args()
    if args.aac_fixture and not args.aac_fallback:
        parser.error("--aac-fixture requires --aac-fallback")
    try:
        site = local_origin(args.site_origin, "bita.localhost")
        staff = local_origin(args.staff_origin, "panel.bita.localhost")
    except ValueError as err:
        parser.error(str(err))
    mobile = os.environ.get("BITA_SMOKE_PATIENT_MOBILE", "")
    code = os.environ.get("BITA_TEST_OTP", "")
    admin = os.environ.get("BITA_SMOKE_STAFF_USERNAME", "")
    password = os.environ.get("BITA_SMOKE_STAFF_PASSWORD", "")
    if not re.fullmatch(r"0900000[0-9]{4}", mobile) or not re.fullmatch(r"[0-9]{6}", code) or not all((admin, password)):
        parser.error("Provide fresh synthetic staff fixtures, a fresh synthetic mobile and fixture OTP")

    with sync_playwright() as playwright:
        options = {"headless": not args.headed}
        if args.executable:
            options["executable_path"] = args.executable
        if args.browser == "chromium":
            options["args"] = ["--use-fake-device-for-media-stream"]
        if args.browser == "firefox":
            options["firefox_user_prefs"] = {"media.navigator.streams.fake": True, "media.navigator.permission.disabled": True}
        browser = getattr(playwright, args.browser).launch(**options)
        admin_page = browser.new_page()
        login_staff(admin_page, staff, admin, password)
        doctor_name, doctor_password = create_doctor(admin_page)
        admin_page.close()
        patient_context = browser.new_context(viewport={"width": 390, "height": 844})
        doctor_context = browser.new_context(viewport={"width": 390, "height": 844})
        for context, origin in ((patient_context, site), (doctor_context, staff)):
            if args.browser != "firefox":
                context.grant_permissions(["microphone"], origin=origin)
            if args.aac_fixture:
                # Exercise the selection branch when the local browser cannot encode AAC.
                data = base64.b64encode(args.aac_fixture.read_bytes()).decode("ascii")
                context.add_init_script(f"""(() => {{
                  const recording = Uint8Array.from(atob('{data}'), char => char.charCodeAt(0));
                  window.MediaRecorder = class {{
                    static isTypeSupported(type) {{ return type === 'audio/mp4;codecs=mp4a.40.2'; }}
                    constructor(stream, options) {{
                      if (stream.getAudioTracks().length !== 1 || options.audioBitsPerSecond !== 32000 ||
                          !this.constructor.isTypeSupported(options.mimeType)) throw new Error('Invalid capture settings');
                      this.mimeType = options.mimeType;
                      this.state = 'inactive';
                    }}
                    start() {{ this.state = 'recording'; }}
                    stop() {{
                      this.state = 'inactive';
                      queueMicrotask(() => {{
                        this.ondataavailable({{ data: new Blob([recording], {{ type: this.mimeType }}) }});
                        this.onstop();
                      }});
                    }}
                  }};
                }})()""")
            elif args.aac_fallback:
                # Exercise the fallback with the browser's real MP4 recorder.
                context.add_init_script("""(() => {
                  const supported = MediaRecorder.isTypeSupported.bind(MediaRecorder);
                  MediaRecorder.isTypeSupported = type => !type.startsWith('audio/webm') && supported(type);
                })()""")
        patient, doctor = patient_context.new_page(), doctor_context.new_page()
        login_patient(patient, site, mobile, code)
        login_staff(doctor, staff, doctor_name, doctor_password)
        patient_frames, doctor_frames = track_commands(patient), track_commands(doctor)
        conversation = open_conversation(patient, site)
        assert doctor.goto(f"{staff}/en/chat/{conversation}").ok
        alternate_played = exercise_voice(patient, doctor, patient_frames, doctor_frames, site, staff,
                                          args.aac_fallback, args.browser == "chromium" and not args.aac_fallback)
        recording = "AAC fixture" if args.aac_fixture else "AAC" if args.aac_fallback else "Opus"
        print(f"PASS {args.browser} {browser.version} {recording}: "
              f"capture, private upload retry, original playback, reconnect, alternate playback={alternate_played}", flush=True)
        browser.close()


if __name__ == "__main__":
    main()
