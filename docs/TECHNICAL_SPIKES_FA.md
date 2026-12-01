# SET-005 — نتایج نمونه‌های فنی

نمونه‌ها فقط در `harness/spikes/` قرار دارند و هیچ مسیر runtime محصول ندارند. همه داده‌ها ساختگی، فایل‌ها و SQLite در دایرکتوری موقت و ارتباط transport روی یک جفت سوکت بدون نام هستند. اتصال provider، سرور خارجی، پورت listening یا کلید عملیاتی در نمونه وجود ندارد.

## شواهد اجرا

| دستور | نتیجه | حدود |
|---|---|---|
| `python3 -B harness/spikes/phase_00.py` | ۷ تست موفق؛ Python 3.12.3، SQLite 3.45.1، botocore 1.34.46 | OTP لندینگ پس از تأیید فرم و کپچا، خطا/timeout و عدم ارسال، ورود عادی بدون کپچا، retry worker پس از بازکردن مجدد DB، نسخه و rollback migration، S3 stub/presign، Verify mock با timeout، ناسازگاری، تکرار و آزادشدن Hold/مسدودی. botocore یک DeprecationWarning برای utcnow داد. |
| `python3 -B harness/spikes/local_transport.py` | ۳ تست موفق؛ فرمان با اجازه اجرای جفت‌سوکت محلی | HTTP Upgrade واقعی، پاسخ handshake، ping/pong ماسک‌شده، قطع و بازیابی cursor بر اساس scope، احراز مجوز فایل، رد MIME نامعتبر و body ناقص. ۵۰٬۰۰۰٬۰۰۰ بایت از مسیر HTTP stream شد و ۵۰٬۰۰۰٬۰۰۱ با 413 قبل از دریافت body رد شد. |
| `python3` با `compile` روی هر دو فایل | موفق | syntax مستقل از تولید pycache. |
| `git diff --cached --check` | بررسی commit | بررسی whitespace روی snapshot دقیق فایل‌های ثبت‌شده. |

`socket.socketpair()` در sandbox با `PermissionError: [Errno 1] Operation not permitted` رد شد. probe و اجرای تست transport فقط با اجازه همان فرمان اجرا شدند. برای نمونه upload از تشخیص signature ساختگی PNG، فایل محلی قرنطینه و کنترل مالک استفاده شد. تأیید نوع واقعی، امنیت bucket/Policy، اسکن، wire protocol S3 و Nginx جزء اثبات این نتیجه نیستند. presign با endpoint ساختگی و credential نمونه تولید شد و هیچ درخواست S3 ارسال نشد.

در نمونه پرداخت واحد داخلی ۲۰۰٬۰۰۰ تومان و مبلغ Mock Verify برابر ۲٬۰۰۰٬۰۰۰ ریال است. callback موفقیت اعلام نمی‌کند. Verify نامطابق وضعیت رزرو را جلو نمی‌برد. timeout در pending می‌ماند و اثر مالی تکراری ثبت نمی‌شود. نتیجه دیرهنگام بعد از Hold یا تغییر وضعیت بیمار به تطبیق می‌رود. mock فقط قرارداد نمونه را می‌سنجد؛ کدها، فرم پاسخ و واحد واقعی provider باید در PAY-001 با Sandbox مجاز تطبیق داده شوند. عودت خارج سامانه باقی است.

## ADR-16 — گزینه‌های اجرای فازهای بعد

وضعیت `Proposed`. مالک ارزیابی تیم مهندسی. قرارداد منتخب از [ADR-14](ADR_PHASE_00_FA.md) و تست‌ها جداست. تصمیم نسخه‌ها و تأیید با محیط Go و کارت وابسته انجام می‌شود.

| موضوع | گزینه پیشنهادی و علت | پیش‌نیاز تأیید |
|---|---|---|
| HTTP و WebSocket | Chi به‌عنوان نامزد routing و `github.com/coder/websocket` برای context، ping/pong و سازگاری `net/http`. cursor و حذف رویداد تکراری از قرارداد دامنه می‌آیند. [مخزن کتابخانه](https://github.com/coder/websocket) | Go، تست reconnect/Origin چند process، Nginx و کنترل اندازه frame در INF-004 و CHAT-003. |
| فایل | AWS SDK for Go v2 و S3-compatible خصوصی. کنترل stream در مسیر Backend با بررسی MIME، طول و session؛ دانلود با proxy یا presign کوتاه‌عمر پس از مجوز. [مستند SDK](https://docs.aws.amazon.com/sdk-for-go/v2/developer-guide/go_s3_code_examples.html) | MinIO/S3 مصنوعی، bucket policy، scope، hard limit، اسکن و افت اتصال در CHAT-004. |
| OTP و ArCaptcha | adapter با timeout و خطای قابل retry، purpose و نسخه draft در Backend. شمارنده retry داخلی و job ID. worker نمونه mock با حذف اثر تکراری است؛ رفتار provider هنگام timeout پس از پذیرش باید جدا اثبات شود. | قرارداد رسمی provider و نمونه کنترل‌شده AUTH-001 بدون ارسال واقعی در این فاز. |
| پرداخت | adapter مجزا با `zibal` برای Sandbox، تطبیق سفارش/مبلغ در server و مانع دوباره‌کاری. سیاست مالی Verify فاقد Hold در رجیستر باز است. | مجوز اجرای Zibal Sandbox بیرونی با داده ساختگی، سپس PAY-001 و QA-001. |
| Worker | Asynq نامزد صف Redis و backoff؛ outbox PostgreSQL و handler idempotent الزامات طراحی‌اند. [مخزن Asynq](https://github.com/hibiken/asynq) | آزمون lease/رقابت worker، retry واقعی Redis و shutdown بعد از INF-004. |
| Migration | goose با SQL نسخه‌دار و Job یک‌باره؛ pgx به‌عنوان نامزد دسترسی PostgreSQL. [مخزن goose](https://github.com/pressly/goose) | PostgreSQL server و ابزار Go؛ اجرای up/retry/rollback و locking روی DB ساختگی در INF-005. SQLite فقط fixture طراحی است. |

## حدود تکمیل

- Go، Docker، MinIO، Redis server و PostgreSQL server/ابزار migration در محیط پیدا نشدند. `psql 16.15` صرفاً کلاینت بود. نسخه‌ها و صحت کتابخانه‌های Go، رفتار DB و صف واقعی در این نشست سنجیده نشدند.
- Sandbox بیرونی زیبال و Verify واقعی Sandbox، ویجت ArCaptcha و Kavenegar بیرونی اجرا نشدند. برای تست تابع سرویس بیرونی باید محیط کنترل‌شده و اجازه لازم فراهم شوند. هیچ پیامک، پرداخت یا انتقال عودت واقعی انجام نشد.
- پذیرش آزمون‌های یکپارچه Go، S3-compatible، Redis/PostgreSQL و Verify Sandbox باز است. کارت در `Blocked` می‌ماند. اثر مستقیم روی INF-002، INF-004، CHAT-003 و PAY-001 طبق وابستگی YAML است؛ INF-005 از مسیر INF-004 نیز وابسته است.
