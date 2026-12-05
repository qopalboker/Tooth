#!/usr/bin/env python3
"""Verify localized 404s on both standalone Next.js apps."""

import argparse
from contextlib import ExitStack
from pathlib import Path

from playwright.sync_api import expect, sync_playwright

from foundation_browser import launch


COPY = {
    "fa": ("rtl", "۴۰۴ — صفحه پیدا نشد", "صفحهٔ درخواستی در دسترس نیست."),
    "en": ("ltr", "404 — Page not found", "The requested page is unavailable."),
}
PATHS = {
    "site": (
        "/missing", "/missing/nested/path", "/portal/missing",
        "/portal/chat/not-a-conversation-id", "/portal/chat/missing/nested",
    ),
    "staff": (
        "/missing", "/missing/nested/path", "/chat/not-a-conversation-id",
        "/patients/not-a-patient-id", "/calendar/missing/nested",
    ),
}
UNMATCHED = "/missing/nested/path"


def verify_page(page, url, locale):
    direction, title, message = COPY[locale]
    response = page.goto(url)
    assert response and response.status == 404 and response.url == url, (url, response)
    html = response.text()
    assert f"<title>{title}</title>" in html and 'name="robots" content="noindex' in html, url
    expect(page.locator("html")).to_have_attribute("lang", locale)
    expect(page.locator("html")).to_have_attribute("dir", direction)
    expect(page).to_have_title(title)
    expect(page.get_by_role("heading", level=1)).to_have_text(title)
    expect(page.get_by_text(message, exact=True)).to_be_visible()
    robots = page.locator("meta[name=robots]").evaluate_all(
        "(tags) => tags.flatMap(tag => tag.content.split(',').map(directive => directive.trim()))"
    )
    assert "noindex" in robots and "index" not in robots, (url, robots)
    assert page.evaluate("document.documentElement.scrollWidth <= window.innerWidth")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--chromium", type=Path, required=True)
    parser.add_argument("--node", type=Path, required=True)
    parser.add_argument("--evidence-dir", type=Path)
    args = parser.parse_args()
    if args.evidence_dir:
        args.evidence_dir.mkdir(parents=True, exist_ok=True)

    root = Path(__file__).resolve().parents[2]
    with ExitStack() as cleanup:
        origins = {
            "site": launch(root, "site", "127.0.0.1", 3317, args.node, cleanup),
            "staff": launch(root, "staff", "127.0.0.1", 3318, args.node, cleanup),
        }
        playwright = cleanup.enter_context(sync_playwright())
        browser = playwright.chromium.launch(executable_path=args.chromium)
        cleanup.callback(browser.close)
        for width in (320, 1440):
            with browser.new_context(viewport={"width": width, "height": 780}) as context:
                page = context.new_page()
                for app, origin in origins.items():
                    for locale in COPY:
                        for suffix in PATHS[app]:
                            verify_page(page, f"{origin}/{locale}{suffix}", locale)
                            if args.evidence_dir and suffix == "/missing":
                                page.screenshot(path=args.evidence_dir / f"{app}-{locale}-{width}-404.jpg")
                        print(f"PASS {app} {locale} {width}px and {len(PATHS[app])} 404 routes", flush=True)
        with browser.new_context(java_script_enabled=False) as context:
            page = context.new_page()
            for origin in origins.values():
                for locale in COPY:
                    verify_page(page, f"{origin}/{locale}{UNMATCHED}", locale)
            print("PASS server-rendered fallback for unmatched paths", flush=True)


if __name__ == "__main__":
    main()
