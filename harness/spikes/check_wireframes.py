"""Exercise the local Phase 0 wireframes with Chromium and Playwright."""
import argparse
import os
from pathlib import Path
import re
import socket

from playwright.sync_api import expect, sync_playwright


def follow(page, link, target):
    expect(link).to_have_attribute("href", f"#{target}")
    link.focus()
    page.keyboard.press("Enter")
    expect(page).to_have_url(re.compile(rf"#{re.escape(target)}$"))
    expect(page.locator(f"#{target}")).to_be_in_viewport()


def exercise(page, locale, direction, width):
    article = page.locator(f"#{locale}")
    expect(article).to_have_attribute("lang", locale)
    expect(article).to_have_css("direction", direction)
    public = article.locator(f"#{locale}-public")
    expect(public.locator('a[href$="-patient-review"], a[href$="-staff"]')).to_have_count(0)
    hero = public.locator(".hero")
    columns = hero.evaluate("el => getComputedStyle(el).gridTemplateColumns.split(' ').length")
    assert columns == (1 if width < 640 else 2), (width, locale, columns)

    consult = article.locator(f"#{locale}-consult")
    follow(page, hero.locator("a.primary"), f"{locale}-consult")
    tooth = consult.locator('fieldset input[value="11"]')
    tooth.focus()
    page.keyboard.press("Space")
    expect(tooth).to_be_checked()
    expect(consult.locator('input[type="file"]')).to_be_enabled()

    details = consult.locator("details")
    summary = details.locator("summary")
    summary.focus()
    page.keyboard.press("Enter")
    expect(details).to_have_attribute("open", "")
    page.keyboard.press("Tab")
    placeholder = details.get_by_role("button")
    expect(placeholder).to_be_focused()
    expect(placeholder).to_have_attribute("aria-describedby", f"{locale}-captcha-help")
    expect(details.locator(f"#{locale}-captcha-help")).to_be_visible()
    expect(details.get_by_role("alert")).to_be_visible()
    expect(details.locator('input[autocomplete="one-time-code"]')).to_be_disabled()
    expect(article.locator(f'#{locale}-login input[autocomplete="one-time-code"]')).to_be_enabled()
    expect(placeholder).to_have_css("transition-duration", "0s")
    expect(page.locator("html")).to_have_css("scroll-behavior", "auto")

    patient = article.locator(f"#{locale}-patient")
    staff = article.locator(f"#{locale}-staff")
    for panel in (patient, staff):
        expect(panel.locator(".tabs > a")).to_have_count(4)
        expect(panel.locator(".panel")).to_have_css("display", "grid" if width >= 1024 else "flex")
        expect(panel.locator(".tabs")).to_have_css("order", "2" if width < 640 else "0")
    expect(patient.locator("button:disabled")).to_have_count(3)
    expect(patient.get_by_role("status").filter(has_text=re.compile("reconnecting|اتصال مجدد", re.I))).to_have_count(1)

    clock = staff.locator("a.clock")
    expect(clock).to_contain_text(re.compile("۲۱:۳۰|21:30"))
    follow(page, clock, f"{locale}-staff-calendar")
    expect(staff.locator("time").first).to_have_attribute("datetime", "2026-12-01T21:30:00+03:30")
    expect(staff.locator('input[type="datetime-local"]')).to_have_value("2026-12-01T21:30")

    alerts = staff.locator(f"#{locale}-staff-dash")
    for resource in ("thread", "request-detail"):
        target = f"{locale}-staff-{resource}"
        follow(page, alerts.locator(f'a[href="#{target}"]'), target)
    follow(page, page.locator(f'main > nav a[hreflang="{locale}"]'), locale)
    scroll_width = page.evaluate("document.documentElement.scrollWidth")
    assert scroll_width <= width, (width, locale, scroll_width)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--chromium", type=Path, required=True)
    parser.add_argument("--evidence-dir", type=Path)
    args = parser.parse_args()
    if os.getuid() == 0 or {name for _, name in socket.if_nameindex()} != {"lo"}:
        parser.error("Use an unprivileged user in a namespace with only loopback")
    wireframe = Path(__file__).resolve().parents[2] / "docs" / "PHASE_00_WIREFRAMES.html"
    if args.evidence_dir:
        args.evidence_dir.mkdir(parents=True, exist_ok=True)

    with sync_playwright() as playwright:
        browser = playwright.chromium.launch(executable_path=args.chromium)
        print(f"Chromium {browser.version}")
        for width, height in ((320, 900), (768, 1024), (1440, 1000)):
            viewport = {"width": width, "height": height}
            for locale, direction in (("fa", "rtl"), ("en", "ltr")):
                with browser.new_context(
                    viewport=viewport, offline=True, reduced_motion="reduce",
                    locale="fa-IR" if locale == "fa" else "en-US",
                ) as context:
                    page = context.new_page()
                    requests = []
                    page.on("request", lambda request: requests.append(request.url))
                    page.goto(wireframe.as_uri())
                    exercise(page, locale, direction, width)
                    assert set(requests) == {wireframe.as_uri()}, requests
                    if args.evidence_dir:
                        page.screenshot(path=args.evidence_dir / f"{locale}-{width}.png")
                    print(f"PASS {width}x{height} {locale}/{direction}", flush=True)
        browser.close()


if __name__ == "__main__":
    main()
