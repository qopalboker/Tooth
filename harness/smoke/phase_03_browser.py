#!/usr/bin/env python3
"""Verify the Phase 3 public preview from the standalone Site build."""
import argparse
from contextlib import ExitStack
from pathlib import Path
import re
from xml.etree import ElementTree

from playwright.sync_api import expect, sync_playwright

from foundation_browser import launch


COPY = {
    "fa": ("rtl", "بیتا اندودنتیکس", "شروع مشاوره اولیه رایگان", "مشاوره اولیه رایگان",
           "بازبینی فرم", "پنل بیمار"),
    "en": ("ltr", "BITA Endodontics", "Start a free initial consultation", "Free initial consultation",
           "Review form", "Patient portal"),
}
SECTIONS = {
    "services": ("خدمات", "Services"),
    "doctor": ("معرفی پزشک", "About the doctor"),
    "faq": ("پرسش‌های متداول", "Frequently asked questions"),
    "contact": ("تماس با مطب", "Contact"),
    "privacy": ("حریم خصوصی", "Privacy"),
    "terms": ("شرایط استفاده", "Terms of use"),
}
REVIEW_NOTICE = {
    "fa": {"privacy": "متن حریم خصوصی در حال بازبینی است.",
           "terms": "متن شرایط استفاده در حال بازبینی است."},
    "en": {"privacy": "The privacy notice is under review.",
           "terms": "The terms of use are under review."},
}
CANONICAL_ORIGIN = "https://bita-site-preview.test"


def expect_public_metadata(page, locale, suffix, title):
    expect(page).to_have_title(title)
    expect(page.locator('meta[name="description"]')).to_have_attribute("content", re.compile(r".+"))
    canonical = f"{CANONICAL_ORIGIN}/{locale}{suffix}"
    expect(page.locator('link[rel="canonical"]')).to_have_attribute("href", canonical)
    expect(page.locator('meta[property="og:url"]')).to_have_attribute("content", canonical)
    for language in COPY:
        expect(page.locator(f'link[rel="alternate"][hreflang="{language}"]')).to_have_attribute(
            "href", f"{CANONICAL_ORIGIN}/{language}{suffix}",
        )
    expect(page.locator('meta[name="robots"]')).to_have_attribute("content", "noindex, nofollow")


def check_crawler_routes(context, origin):
    robots = context.request.get(f"{origin}/robots.txt")
    assert robots.ok
    assert "User-Agent: *" in robots.text()
    assert "Allow: /" in robots.text()
    assert f"Sitemap: {CANONICAL_ORIGIN}/sitemap.xml" in robots.text()

    sitemap = context.request.get(f"{origin}/sitemap.xml")
    assert sitemap.ok
    urlset = ElementTree.fromstring(sitemap.text())
    assert urlset.tag == "{http://www.sitemaps.org/schemas/sitemap/0.9}urlset"
    assert len(urlset) == 0, "Draft and private URLs must stay out of the sitemap"


def exercise(context, origin, locale, width):
    direction, brand, call_to_action, title, review, portal = COPY[locale]
    page = context.new_page()
    errors = []
    outside = []
    api_calls = []
    mutations = []
    page.on("pageerror", lambda error: errors.append(str(error)))

    def handle_request(route):
        url = route.request.url
        if not url.startswith(f"{origin}/"):
            outside.append(url)
            route.abort()
        else:
            if url.startswith(f"{origin}/api/"):
                api_calls.append(url)
            if route.request.method != "GET":
                mutations.append(url)
            route.continue_()

    page.route("**/*", handle_request)
    home = page.goto(f"{origin}/{locale}?utm_source=fixture&utm_medium=synthetic&utm_campaign=phase3")
    assert home and home.ok
    page.wait_for_load_state("networkidle")
    assert context.cookies() == [], "A visit alone must not create tracking cookies"
    assert page.evaluate("localStorage.length + sessionStorage.length") == 0
    expect(page.locator("html")).to_have_attribute("lang", locale)
    expect(page.locator("html")).to_have_css("direction", direction)
    expect(page.get_by_role("heading", level=1)).to_have_text(brand)
    expect_public_metadata(page, locale, "", brand)
    assert page.locator('script[type="application/ld+json"]').count() == 0
    expect(page.get_by_role("link", name=portal)).to_have_attribute("href", f"/{locale}/portal")
    expect(page.locator("#services")).to_be_visible()
    expect(page.locator("#doctor")).to_be_visible()
    assert page.evaluate("document.documentElement.scrollWidth") == width
    assert page.get_by_text("رزرو نوبت", exact=False).count() == 0
    assert page.get_by_text("Book appointment", exact=False).count() == 0
    assert page.locator("form, #booking, [data-demo-form]").count() == 0
    assert page.locator('a[href*="booking"], a[href*="staff"], a[href*="panel."]').count() == 0
    for section in SECTIONS:
        expect(page.locator(f'a[href="/{locale}/{section}"]')).to_have_count(1)
    assert page.locator('a[href$="/articles"], a[href$="/blog"]').count() == 0

    calls = page.get_by_role("link", name=call_to_action, exact=True)
    expect(calls).to_have_count(2)
    for call in calls.all():
        expect(call).to_have_attribute("href", f"/{locale}/consultation")
    calls.first.focus()
    page.keyboard.press("Enter")
    expect(page).to_have_url(f"{origin}/{locale}/consultation")
    expect(page.get_by_role("heading", level=1)).to_have_text(title)
    expect(page.get_by_role("button", name=review)).to_be_visible()
    expect(page.locator('meta[name="robots"]')).to_have_attribute("content", "noindex, nofollow")
    assert page.locator('link[rel="canonical"], link[hreflang]').count() == 0
    expect(page.locator("form")).to_have_count(1)
    assert page.evaluate("document.documentElement.scrollWidth") == width

    other, label = ("en", "English") if locale == "fa" else ("fa", "فارسی")
    page.get_by_role("link", name=label).click()
    expect(page).to_have_url(f"{origin}/{other}/consultation")
    page.goto(origin)
    expect(page).to_have_url(f"{origin}/{other}")

    heading_index = 0 if locale == "fa" else 1
    for section, headings in SECTIONS.items():
        response = page.goto(f"{origin}/{locale}/{section}")
        assert response and response.ok
        expect(page.locator("html")).to_have_attribute("lang", locale)
        expect(page.locator("html")).to_have_css("direction", direction)
        expect(page.get_by_role("heading", level=1)).to_have_text(headings[heading_index])
        expect_public_metadata(page, locale, f"/{section}", headings[heading_index])
        expect(page.get_by_role("link", name=call_to_action, exact=True)).to_have_attribute(
            "href", f"/{locale}/consultation",
        )
        expect(page.get_by_role("link", name=label)).to_have_attribute("href", f"/{other}/{section}")
        if section in REVIEW_NOTICE[locale]:
            expect(page.get_by_text(REVIEW_NOTICE[locale][section])).to_be_visible()
        assert page.evaluate("document.documentElement.scrollWidth") == width
    page.get_by_role("link", name=label).click()
    expect(page).to_have_url(f"{origin}/{other}/terms")
    expect(page.get_by_role("heading", level=1)).to_have_text(SECTIONS["terms"][1 - heading_index])

    assert page.goto(f"{origin}/{locale}/portal/login").ok
    expect(page.locator('meta[name="robots"]')).to_have_attribute("content", "noindex, nofollow")
    assert page.locator('link[rel="canonical"], link[hreflang]').count() == 0
    assert page.goto(f"{origin}/{locale}/missing").status == 404
    for deferred in ("articles", "blog"):
        assert page.goto(f"{origin}/{locale}/{deferred}").status == 404
    assert page.goto(f"{origin}/de/services").status == 404

    assert not errors, errors
    assert not outside, outside
    assert not api_calls, api_calls
    assert not mutations, mutations
    page.close()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--chromium", type=Path, required=True)
    parser.add_argument("--node", type=Path, required=True)
    parser.add_argument("--port", type=int, default=3303)
    args = parser.parse_args()
    root = Path(__file__).resolve().parents[2]
    with ExitStack() as cleanup:
        origin = launch(root, "site", "127.0.0.1", args.port, args.node, cleanup,
                        {"BITA_PUBLIC_URL": CANONICAL_ORIGIN})
        playwright = cleanup.enter_context(sync_playwright())
        browser = playwright.chromium.launch(executable_path=args.chromium)
        cleanup.callback(browser.close)
        with browser.new_context() as context:
            check_crawler_routes(context, origin)
        for width, height in ((320, 900), (768, 1024), (1440, 1000)):
            for locale in COPY:
                with browser.new_context(viewport={"width": width, "height": height},
                                         reduced_motion="reduce") as context:
                    exercise(context, origin, locale, width)
                print(f"PASS {locale} {width}x{height}", flush=True)


if __name__ == "__main__":
    main()
