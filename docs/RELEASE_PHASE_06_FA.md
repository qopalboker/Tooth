# اجرای محلی و انتشار BITA

## محیط تست

از `compose.yaml` و محیط اجرای موجود استفاده کنید. برای آزمون‌ها پروژهٔ Compose با volume تازه و داده ساختگی انتخاب کنید. از `.env.example` کلید ساختگی Identity، OTP، Captcha و کلید هگز ۶۴ رقمی ساختگی Payment Settings را برای همان پروژه تنظیم کنید. زیبال در fixture خاموش است. Kavenegar و ArCaptcha زنده را فعال نکنید. پنل‌ها به‌ترتیب از `bita.localhost` و `panel.bita.localhost` روی پورت توسعه استفاده می‌کنند.

```bash
export BITA_CI_PROJECT=bita-phase6
bash scripts/ci.sh compose
node scripts/smoke-compose.mjs --project bita-phase6 --port "${BITA_DEV_PORT:-8080}"
```

خروجی schema و build، Commit SHA تمیز و Image ID سه سرویس buildشده را به شواهد همان اجرا وصل کنید. API و Worker یک Image دارند. با پیکربندی توسعه، همه سرویس‌های داخلی در شبکه خصوصی‌اند و تنها ورودی Nginx روی loopback منتشر می‌شود.

## بررسی سرور منتخب مالک

پیش از تحویل، نسخهٔ ثبت‌شده با تنظیمات همان میزبان و حساب‌های ساختگی بررسی می‌شود. TLS، Host header و Cookieهای امن و مجزا، health، مسیر WebSocket، آپلود خصوصی، Backup/Restore و UAT را بررسی کنید. Image سرور را بدون build tag توسعه آماده کنید. با تنظیمات سرور از Secretهای مجاز محیط و فضای خصوصی فایل استفاده کنید. فعال‌سازی ارائه‌دهنده زنده، تغییر DNS و Go-live نیازمند مجوز صریح مالک است. Bootstrap کنونی اولین کارمند برای توسعه و تست ساختگی تعریف شده است. فرایند حساب نخست در محیط عملیاتی پیش از Go-live باید تعیین و آزموده شود.

پیش از migration یک‌باره، از PostgreSQL و اشیای خصوصی checkpoint سازگار بگیرید. نسخه و Image قبلی را ثبت کنید. اگر smoke ناموفق بود، ترافیک را متوقف و در صورت سازگاری schema با نسخه قبلی، همان Imageهای قبلی را بازگردانید. تمرین بازیابی پشتیبان در مقصد خالی و تأیید مالک برای هر بازگردانی داده عملیاتی لازم است. UAT، ضبط و پخش Safari بومی در macOS و iPhone و هر بازآزمایی لازم را پیش از تحویل ثبت کنید.

Commitهای مستقل روی شاخه محلی تحویل می‌شوند. Push را مالک انجام می‌دهد.
