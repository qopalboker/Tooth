# INF-003 — کنترل‌های CI

[Foundation CI](../.github/workflows/foundation.yml) برای pull request، merge queue و تغییرات main تعریف شده است. jobهای frontend، backend و Compose همان فرمان‌های [scripts/ci.sh](../scripts/ci.sh) را اجرا می‌کنند. CI با GitHub Actions و دسترسی خواندن محتوا تعریف شده است. نسخه actionها به commit SHA ثابت شده‌اند. Node، npm، Go، Imageهای پایه و وابستگی‌های npm/Go در تنظیمات و lockfile ثبت شده‌اند.

| Job | کنترل‌ها |
|---|---|
| frontend | نصب از lockfile، ESLint، TypeScript، سه تست locale/cookie/redirect و build جداگانه دو اپ. |
| backend | gofmt، تأیید ماژول، Go tests معمول و build tag توسعه، vet و Staticcheck با نسخه ثابت. |
| compose | build Imageها، بالا آمدن استک و migration روی PostgreSQL تمیز، اجرای دوباره migration با صفر تغییر، آزمون سلامت و مسیر واقعی Nginx، WS و فایل خصوصی. cleanup پروژه آزمایشی پس از run. |
| foundation-checks | نتیجه هر سه job باید success باشد. `always()` باعث ارزیابی نتیجه حتی پس از شکست یا skip job وابسته می‌شود. |

## اجرای محلی

```bash
bash scripts/ci.sh frontend
bash scripts/ci.sh backend
bash scripts/ci.sh compose
docker compose -p foundation-ci down --volumes
```

برای پروژه تست محلی روی پورتی غیر از ۸۰۸۰ می‌توان `BITA_DEV_PORT` را تعیین کرد. Compose و فرمان اثر آن را از همان environment می‌خوانند. volumeهای پروژه `foundation-ci` برای داده ساختگی‌اند.

## بررسی معوق GitHub

طبق OD-31 این بررسی Deferred است. اسکریپت‌های محلی برای کنترل کیفیت در دسترس‌اند و مالک Push را انجام می‌دهد. [تصمیم مالک](OPEN_DECISIONS_FA.md#od-31--کیفیت-و-انتشار-فاز-۶)

[تعریف Ruleset](../.github/foundation-ruleset.json) branch پیش‌فرض را هدف می‌گیرد و PR، به‌روز بودن commit با branch مقصد و check `foundation-checks` را الزامی می‌کند. فایل با schema رسمی ایجاد ruleset اعتبارسنجی شد. برای پذیرش آتی hosted باید workflow روی GitHub نتیجه check داشته باشد، Ruleset با منبع GitHub Actions فعال شود و یک PR آزمایشی شکست و اصلاح را نشان دهد. در اجرای Phase 1 همه عملیات روی شاخه محلی انجام شدند. اجرای PR میزبانی‌شده و فعال‌سازی قواعد مخزن خارج از حدود عملیات این اجرا بودند. [Required status checks](https://docs.github.com/en/pull-requests/how-tos/merge-and-close-pull-requests/troubleshooting-required-status-checks) · [قواعد GitHub](https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-rulesets/available-rules-for-rulesets)
