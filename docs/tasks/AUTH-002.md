# AUTH-002 — ورود کارکنان و نشست مستقل

- **فاز:** ۲ — هویت و پنل‌ها
- **وضعیت اولیه:** Backlog
- **وابستگی:** INF-004, INF-005

## هدف
ورود username/password را فقط در پنل کارکنان بساز.

## محدوده کار
StaffAccount، Argon2id، login/logout، session rotation، lockout/rate-limit و جداسازی cookie/session از بیمار.

## معیارهای پذیرش
- [ ] ورود staff در رابط بیمار نمایش داده نشود؛ حساب توسط سوپرادمین مدیریت شود؛ password خام هرگز ذخیره/log نشود.

## تست‌های موردنیاز
تست brute-force controls، session fixation، logout و جداسازی نشست‌ها.

## شرط توقف
اگر اجرای درست تسک به یک تصمیم باز وابسته است، حدس نزن؛ وضعیت را Blocked کن و تصمیم لازم را در گزارش بنویس.

## گزارش اجرا

- پیش‌پرواز Ready با INF-004 و INF-005 در Done. هویت و نشست کارکنان در Go، فرم ورود RTL/LTR و guard سمت سرور در Next.js و مسیر مستقل در Compose ثبت شدند.
- Migration `00003_staff_identity.sql` جدول‌های حساب، نشست و رخدادهای امنیتی کم‌داده را ایجاد می‌کند. API شامل `POST/DELETE /staff/session`، `GET /staff/me` و ثبت/غیرفعال‌سازی یا تغییر رمز حساب از مسیر `/staff/accounts` برای سوپرادمین است. رویداد دامنه یا انتشار WebSocket ندارد.
- Argon2id از `golang.org/x/crypto v0.58.0` با salt تصادفی استفاده می‌کند. `bita-db staff-bootstrap` پس از migration، فقط در محیط توسعه/تست با `BITA_BOOTSTRAP_STAFF_USERNAME` و `BITA_BOOTSTRAP_STAFF_PASSWORD` تزریق‌شده در محیط یک حساب اولیه می‌سازد. حساب‌های بعدی از API سوپرادمین ساخته می‌شوند.
- آزمون یکپارچه روی PostgreSQL/Redis موقت، جدایی realm، رد مبدأ دیگر، قفل موقت، چرخش و ابطال نشست، خروج، کنترل مدیریت حساب و ذخیره نشدن رمز خام را پاس کرد. اجرای migration واقعی و اجرای تکراری با صفر تغییر موفق بود.
- آزمون Chromium با API واقعی محلی و دو میزبان loopback، هدایت درخواست ناشناس به ورود و نمایش داشبورد چهار تبی پس از ورود در عرض ۳۲۰ پیکسل را پاس کرد. آزمون اول نقص انتقال Host در SSR را آشکار کرد و پس از استفاده از HTTP سمت سرور با میزبان مصوب پاس شد.
- `npm run lint`، `npm run typecheck`، `npm test`، `npm run build`، `node --check scripts/smoke-compose.mjs`، `docker compose config --quiet`، بررسی‌های Go و Staticcheck 0.8.2 و `go build ./cmd/...` پاس شدند.
- ساخت حساب اولیه عملیاتی و سیاست بازیابی در استقرار فاز انتشار بررسی می‌شوند. تست‌ها با داده ساختگی انجام شدند.
- Commit مستقل با شناسه AUTH-002 در Gate فاز ثبت می‌شود.
- وضعیت نهایی Done
