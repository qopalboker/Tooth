#!/usr/bin/env python3
"""Exercise the two independently built standalone Next.js shells in Chromium."""
import argparse
from contextlib import ExitStack
import os
from pathlib import Path
import re
import shutil
import socket
import subprocess
import time
from urllib.error import URLError
from urllib.request import build_opener, ProxyHandler

from playwright.sync_api import expect, sync_playwright


def launch(root, app, host, port, node, cleanup, runtime_env=None):
    out = root / "apps" / app / ".next"
    standalone = out / "standalone" / "apps" / app
    shutil.copytree(out / "static", standalone / ".next" / "static", dirs_exist_ok=True)
    env = {"HOSTNAME": host, "PORT": str(port), "NODE_ENV": "production",
           "NEXT_TELEMETRY_DISABLED": "1"}
    env.update(runtime_env or {})
    process = subprocess.Popen([node, standalone / "server.js"], cwd=standalone, env=env)

    def stop():
        if process.poll() is None:
            process.terminate()
            try:
                process.wait(timeout=10)
            except subprocess.TimeoutExpired:
                process.kill()
                process.wait()

    cleanup.callback(stop)
    origin = f"http://{host}:{port}"
    opener = build_opener(ProxyHandler({}))
    for _ in range(100):
        if process.poll() is not None:
            raise RuntimeError(f"{app} exited before readiness")
        try:
            with opener.open(f"{origin}/fa", timeout=1) as response:
                assert response.status == 200
                return origin
        except URLError:
            time.sleep(0.1)
    raise RuntimeError(f"{app} did not become ready")


def exercise(context, origin, realm, width, evidence):
    page = context.new_page()
    seen = []
    failures = []
    page.on("request", lambda request: seen.append(request.url))
    page.on("pageerror", lambda error: failures.append(str(error)))
    default = page.goto(origin)
    assert default and default.ok
    expect(page.locator("html")).to_have_attribute("lang", "fa")
    expect(page.locator("html")).to_have_css("direction", "rtl")
    if realm == "patient":
        assert page.locator('a[href*="staff"], a[href*="panel."]').count() == 0
        expect(page.get_by_role("heading", level=1)).to_contain_text("بیتا اندودنتیکس")
        page.get_by_role("link", name="پنل بیمار").click()
        expect(page).to_have_url(re.compile(r"/fa/portal$"))
    nav = page.locator("nav.panel-tabs")
    expect(nav.get_by_role("link")).to_have_count(4)
    expect(nav.locator('a[aria-current="page"]')).to_have_text("داشبورد")
    nav.get_by_role("link", name="چت").focus()
    page.keyboard.press("Enter")
    expect(nav.locator('a[aria-current="page"]')).to_have_text("چت")
    expect(page.locator('meta[name="robots"]')).to_have_attribute("content", "noindex, nofollow")
    expect(page.locator(".tab").first).to_have_css("transition-duration", "0s")
    expect(page.locator("body")).to_have_css("font-family", re.compile("Vazirmatn"))
    page.evaluate("document.fonts.ready")
    assert page.evaluate("Array.from(document.fonts).some(f => f.family.includes('Vazirmatn') && f.status === 'loaded')")
    assert page.evaluate("document.documentElement.scrollWidth") == width
    if evidence:
        page.screenshot(path=evidence / f"{realm}-fa-{width}.png")

    page.wait_for_load_state("networkidle")
    page.get_by_role("link", name="English").click()
    subpath = "/portal" if realm == "patient" else ""
    expect(page).to_have_url(f"{origin}/en{subpath}/chat")
    expect(page.locator("html")).to_have_attribute("lang", "en")
    expect(page.locator("html")).to_have_css("direction", "ltr")
    expect(page.get_by_role("heading", level=1)).to_have_text("Chat")
    assert page.evaluate("document.documentElement.scrollWidth") == width
    if evidence:
        page.screenshot(path=evidence / f"{realm}-en-{width}.png")
    page.goto(origin)
    expect(page).to_have_url(f"{origin}/en")
    assert not failures, failures
    assert all(url.startswith(f"{origin}/") for url in seen), seen
    page.close()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--chromium", type=Path, required=True)
    parser.add_argument("--node", type=Path, required=True)
    parser.add_argument("--evidence-dir", type=Path)
    args = parser.parse_args()
    if os.getuid() == 0 or {name for _, name in socket.if_nameindex()} != {"lo"}:
        parser.error("Use an unprivileged user in a namespace with only loopback")
    root = Path(__file__).resolve().parents[2]
    if args.evidence_dir:
        args.evidence_dir.mkdir(parents=True, exist_ok=True)

    with ExitStack() as cleanup:
        site = launch(root, "site", "127.0.0.1", 3100, args.node, cleanup)
        staff = launch(root, "staff", "127.0.0.2", 3200, args.node, cleanup)
        playwright = cleanup.enter_context(sync_playwright())
        browser = playwright.chromium.launch(executable_path=args.chromium)
        cleanup.callback(browser.close)
        for width, height in ((320, 900), (768, 1024), (1440, 1000)):
            for realm, origin in (("patient", site), ("staff", staff)):
                with browser.new_context(
                    viewport={"width": width, "height": height}, reduced_motion="reduce",
                ) as context:
                    exercise(context, origin, realm, width, args.evidence_dir)
                    print(f"PASS {realm} {width}x{height} fa/rtl and en/ltr", flush=True)


if __name__ == "__main__":
    main()
