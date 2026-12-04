# INF-005 — زیرساخت داده و Migration

PostgreSQL منبع حقیقت داده ماندگار است. migrationهای Go/Goose از فایل SQL تعبیه‌شده و قفل session PostgreSQL استفاده می‌کنند. نسخه ۱ جدول زیرساخت `outbox_events` و شاخص pending را می‌سازد. `dedupe_key` یکتا است. زمان‌ها `timestamptz` هستند. داده‌های دامنه، قراردادهای رخداد و پردازش outbox در کارت‌های دامنه تحویل می‌شوند.

## اجرای محلی

`go build -o /tmp/bita-db ./cmd/db` را در `apps/api` اجرا کنید. `up` و `status` به `BITA_DATABASE_URL` وابسته‌اند. اتصال runtime و seed از متغیرهای `BITA_DATABASE_URL`، `BITA_REDIS_URL`، `BITA_S3_ENDPOINT`، `BITA_S3_BUCKET`، `BITA_S3_REGION`، `BITA_S3_ACCESS_KEY` و `BITA_S3_SECRET_KEY` استفاده می‌کنند. برای dev بدون سرویس، مجموعه کاملاً خالی حالت standalone را فعال می‌کند. در staging/production تنظیمات کامل و endpoint HTTPS لازم‌اند. این سند نمونه development است.

```bash
/tmp/bita-db up
/tmp/bita-db status
BITA_ENV=development /tmp/bita-db seed
```

`prepare` همان up و seed را در یک job development اجرا می‌کند. seed فقط برای `BITA_ENV=development` مجاز است. یک شیء `fixtures/foundation.json` در bucket خصوصی و یک سطر outbox با مقدار synthetic و dispatched می‌سازد. کلید یکتا و نام شیء ثابت‌اند، بنابراین retry همان نمونه را حفظ می‌کند. هیچ fixture هویتی یا پرونده بیمار ندارد. API و Worker در صورت تنظیم سرویس‌ها، readiness را با Ping PostgreSQL/Redis و HeadBucket خصوصی می‌سنجند.

## بازگشت و بازیابی

در محیط واقعی ابتدا backup معتبر و نسخه سازگار برنامه لازم است. پیش‌فرض اصلاح رو به جلو با migration تازه است. اجرای Down نسخه ۱ جدول outbox را حذف می‌کند و فقط برای DB ساختگی قابل دورریختن یا با تأیید جداگانه مالک و برنامه بازیابی مجاز است. CLI مسیر down عمومی ندارد. بازیابی باید به DB آزمایشی جداگانه انجام شود.

## شاهد اجرا

در Linux network namespace با تنها رابط loopback و داده ساختگی، PostgreSQL 16.15، Redis 7.0.15 و MinIO تگ `RELEASE.2025-09-07T16-13-09Z` اجرا شدند. `up` بار اول یک نسخه و retry صفر نسخه اعمال کردند. `status` نسخه ۱ بود. `seed` و `prepare` فقط یک سطر ساختگی و شیء خصوصی ایجاد کردند. seed با `BITA_ENV=test` رد شد. readiness قبل از ایجاد bucket مقدار 503 و بعد از آن 200 بود. `pg_dump --format=custom` و `pg_restore --exit-on-error` روی DB تازه همان سطر مصنوعی را بازیابی کردند. processها و داده موقت بعد از تست جمع شدند. SQL و تست در [کارت](tasks/INF-005.md) و [اجرابند محلی فاز صفر](../harness/spikes/run_integration.py) قابل ردیابی‌اند.
