# اجرای محلی و انتشار BITA

## محیط تست

از `compose.yaml` و پروژهٔ Compose تازه با داده ساختگی استفاده کنید. پیش‌فرض محلی برای ورود عادی از OTP ساختگی استفاده می‌کند و کپچا، زیبال و پیامک زنده به تنظیمات مستقل نیاز دارند. پنل‌ها به‌ترتیب از `bita.localhost` و `panel.bita.localhost` روی پورت توسعه استفاده می‌کنند. [راهنمای راه‌اندازی محلی](../README_FA.md#راهاندازی-محلی-با-docker)

```bash
export BITA_CI_PROJECT=bita-phase6
bash scripts/ci.sh compose
node scripts/smoke-compose.mjs --project bita-phase6 --port "${BITA_DEV_PORT:-8080}"
```

خروجی schema و build، Commit SHA تمیز و Image ID سه سرویس buildشده را به شواهد همان اجرا وصل کنید. API و Worker یک Image دارند. با پیکربندی توسعه، همه سرویس‌های داخلی در شبکه خصوصی‌اند و تنها ورودی Nginx روی loopback منتشر می‌شود.

## دامنه و TLS

- `BITA_PUBLIC_DOMAIN=bitaendo.ir` در فایل محیط انتشار، سایت و مسیر پنل بیمار را روی `https://bitaendo.ir` و پنل کارکنان را روی `https://panel.bitaendo.ir` قرار می‌دهد. Compose مقدار `BITA_PUBLIC_URL` و Originهای پنل را از همین دامنه می‌سازد. URLهای canonical و robots.txt هنگام اجرا خوانده می‌شوند.
- پس از مجوز تغییر DNS، رکوردهای A میزبان عمومی و `panel` را به سرور منتخب وصل کنید و برای هر دو میزبان گواهی معتبر بگیرید. `BITA_TLS_DIR` مسیر مطلق پوشه‌ای خارج از مخزن است که `fullchain.pem` و `privkey.pem` در آن قرار دارند. به UID 101 کانتینر Nginx دسترسی خواندن بدهید. پس از تمدید، فایل‌های داخل همان پوشه را به‌روزرسانی و با `nginx -c /tmp/bita-nginx.conf -s reload` در کانتینر Nginx آن‌ها را بارگذاری کنید.
- فایل محیط را از [.env.production.example](../.env.production.example) بسازید. کلیدهای رمزنگاری و هویت را مستقل و پایدار از Secret محیط تأمین کنید. یک Bucket خصوصی سازگار با S3، نشانی HTTPS و مقادیر دسترسی همان Bucket لازم‌اند. برای پیکربندی انتشار PostgreSQL و Redis داخلی‌اند و Nginx فقط ۴۴۳ را منتشر می‌کند. API و Worker برای ارائه‌دهندگان و Storage مسیر HTTPS خروجی دارند.
- در آزمون روی میزبان منتخب، `BITA_RELEASE_ENV=staging`، دامنه و داده ساختگی و پروژهٔ جداگانه مانند `bita-staging` داشته باشید. `BITA_PUBLIC_BIND` به‌طور پیش‌فرض روی loopback است. انتشار بیرونی و تغییر Bind عمومی به تأیید مالک وابسته‌اند. محیط `production` Sandbox زیبال را غیرفعال می‌کند و فعال‌سازی درگاه Production هم به تأیید جداگانه وابسته است.

فرمان نامزد انتشار با فایل محیط حفاظت‌شدهٔ همان میزبان اجرا می‌شود.

```bash
docker compose --env-file .env.production -f compose.yaml -f compose.production.yaml up -d --build
docker compose --env-file .env.production -f compose.yaml -f compose.production.yaml ps -a
```

آدرس بازگشت زیبال از میزبان عمومی و `/api/v1/patient/payments/zibal/callback` ساخته می‌شود. کلید ArCaptcha را برای دامنه عمومی ثبت و در پنل وارد کنید. دستور انتشار، schema را با Job یک‌باره آماده می‌کند. ایجاد حساب نخست عملیاتی به فرایند تحویل و تأیید مالک وابسته است.

## بررسی سرور منتخب مالک

پیش از تحویل، نسخهٔ ثبت‌شده با تنظیمات همان میزبان و حساب‌های ساختگی بررسی می‌شود. TLS، Host header و Cookieهای امن و مجزا، health، مسیر WebSocket، آپلود خصوصی، Backup/Restore و UAT را بررسی کنید. Image سرور را بدون build tag توسعه آماده کنید. با تنظیمات سرور از Secretهای مجاز محیط و فضای خصوصی فایل استفاده کنید. فعال‌سازی ارائه‌دهنده زنده، تغییر DNS و Go-live نیازمند مجوز صریح مالک است. Bootstrap کنونی اولین کارمند برای توسعه و تست ساختگی تعریف شده است. فرایند حساب نخست در محیط عملیاتی پیش از Go-live باید تعیین و آزموده شود.

پیش از migration یک‌باره، از PostgreSQL و اشیای خصوصی checkpoint سازگار بگیرید. نسخه و Image قبلی را ثبت کنید. اگر smoke ناموفق بود، ترافیک را متوقف و در صورت سازگاری schema با نسخه قبلی، همان Imageهای قبلی را بازگردانید. تمرین بازیابی پشتیبان در مقصد خالی و تأیید مالک برای هر بازگردانی داده عملیاتی لازم است. UAT، ضبط و پخش Safari بومی در macOS و iPhone و هر بازآزمایی لازم را پیش از تحویل ثبت کنید.

Commitهای مستقل روی شاخه محلی تحویل می‌شوند. Push را مالک انجام می‌دهد.
