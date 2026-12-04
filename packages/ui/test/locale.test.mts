import assert from "node:assert/strict";
import { test } from "node:test";

import { isLocale, localeFromCookies, localeRedirect } from "../src/locale.ts";

test("the supported locales are fa and en", () => {
  assert.equal(isLocale("fa"), true);
  assert.equal(isLocale("en"), true);
  assert.equal(isLocale("fr"), false);
});

test("language falls back to Persian for missing or invalid preference", () => {
  for (const cookie of [null, "other=en", "bita_locale=fr", "bita_locale=//example.invalid"]) {
    assert.equal(localeFromCookies(cookie), "fa");
  }
  assert.equal(localeFromCookies("other=fixture; bita_locale=en"), "en");
});

test("redirect is relative, private, and does not cache a user preference", () => {
  const request = new Request("http://fixture.invalid/", { headers: { cookie: "bita_locale=en" } });
  const result = localeRedirect(request);
  assert.equal(result.status, 307);
  assert.equal(result.headers.get("location"), "/en");
  assert.equal(result.headers.get("cache-control"), "private, no-store");
});
