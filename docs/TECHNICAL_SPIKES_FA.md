# SET-005 — نتایج نمونه‌های فنی

نمونه‌ها در `harness/spikes/` قرار دارند و صرفاً برای فاز صفر هستند. در اجرای اولیه فایل‌ها و SQLite در دایرکتوری موقت و ارتباط transport روی یک جفت‌سوکت بدون نام بودند. بخش پیگیری، شواهد سرویس‌های موقت loopback را ثبت می‌کند. همه داده‌ها ساختگی‌اند.

## شواهد اجرای اولیه

| دستور | نتیجه | حدود |
|---|---|---|
| `python3 -B harness/spikes/phase_00.py` | ۷ تست موفق؛ Python 3.12.3، SQLite 3.45.1، botocore 1.34.46 | OTP لندینگ پس از تأیید فرم و کپچا، خطا/timeout و عدم ارسال، ورود عادی بدون کپچا، retry worker پس از بازکردن مجدد DB، نسخه و rollback migration، S3 stub/presign، Verify mock با timeout، ناسازگاری، تکرار و آزادشدن Hold/مسدودی. botocore یک DeprecationWarning برای utcnow داد. |
| `python3 -B harness/spikes/local_transport.py` | ۳ تست موفق؛ فرمان با اجازه اجرای جفت‌سوکت محلی | HTTP Upgrade واقعی، پاسخ handshake، ping/pong ماسک‌شده، قطع و بازیابی cursor بر اساس scope، احراز مجوز فایل، رد MIME نامعتبر و body ناقص. ۵۰٬۰۰۰٬۰۰۰ بایت از مسیر HTTP stream شد و ۵۰٬۰۰۰٬۰۰۱ با 413 قبل از دریافت body رد شد. |
| `python3` با `compile` روی هر دو فایل | موفق | syntax مستقل از تولید pycache. |
| `git diff --cached --check` | بررسی commit | بررسی whitespace روی snapshot دقیق فایل‌های ثبت‌شده. |

`socket.socketpair()` در sandbox با `PermissionError: [Errno 1] Operation not permitted` رد شد. probe و اجرای تست transport فقط با اجازه همان فرمان اجرا شدند. برای نمونه upload از تشخیص signature ساختگی PNG، فایل محلی قرنطینه و کنترل مالک استفاده شد. تأیید نوع واقعی، امنیت bucket/Policy، اسکن، wire protocol S3 و Nginx جزء اثبات این نتیجه نیستند. presign با endpoint ساختگی و credential نمونه تولید شد و هیچ درخواست S3 ارسال نشد.

در نمونه پرداخت واحد داخلی ۲۰۰٬۰۰۰ تومان و مبلغ Mock Verify برابر ۲٬۰۰۰٬۰۰۰ ریال است. callback موفقیت اعلام نمی‌کند. Verify نامطابق وضعیت رزرو را جلو نمی‌برد. timeout در pending می‌ماند و اثر مالی تکراری ثبت نمی‌شود. نتیجه دیرهنگام بعد از Hold یا تغییر وضعیت بیمار به تطبیق می‌رود. mock فقط قرارداد نمونه را می‌سنجد؛ کدها، فرم پاسخ و واحد واقعی provider در اجرای Verify واقعی PAY-002 با Sandbox مجاز تطبیق داده می‌شوند. عودت خارج سامانه باقی است.

## ADR-16 — گزینه‌های اجرای فازهای بعد

وضعیت `Proposed`. مالک ارزیابی تیم مهندسی. قرارداد منتخب از [ADR-14](ADR_PHASE_00_FA.md) و تست‌ها جداست. تصمیم نسخه‌ها و تأیید با محیط Go و کارت وابسته انجام می‌شود.

| موضوع | گزینه پیشنهادی و علت | پیش‌نیاز تأیید |
|---|---|---|
| HTTP و WebSocket | Chi به‌عنوان نامزد routing و `github.com/coder/websocket` برای context، ping/pong و سازگاری `net/http`. cursor و حذف رویداد تکراری از قرارداد دامنه می‌آیند. [مخزن کتابخانه](https://github.com/coder/websocket) | Go، تست reconnect/Origin چند process، Nginx و کنترل اندازه frame در INF-004 و CHAT-003. |
| فایل | AWS SDK for Go v2 و S3-compatible خصوصی. کنترل stream در مسیر Backend با بررسی MIME، طول و session؛ دانلود با proxy یا presign کوتاه‌عمر پس از مجوز. [مستند SDK](https://docs.aws.amazon.com/sdk-for-go/v2/developer-guide/go_s3_code_examples.html) | MinIO/S3 مصنوعی، bucket policy، scope، hard limit، اسکن و افت اتصال در CHAT-004. |
| OTP و ArCaptcha | adapter با timeout و خطای قابل retry، purpose و نسخه draft در Backend. شمارنده retry داخلی و job ID. worker نمونه mock با حذف اثر تکراری است؛ رفتار provider هنگام timeout پس از پذیرش باید جدا اثبات شود. | قرارداد رسمی provider و نمونه کنترل‌شده AUTH-001 بدون ارسال واقعی در این فاز. |
| پرداخت | adapter مجزا با `zibal` برای Sandbox، تطبیق سفارش/مبلغ در server و مانع دوباره‌کاری. سیاست مالی Verify فاقد Hold در رجیستر باز است. | پیاده‌سازی adapter در PAY-001؛ Verify واقعی Sandbox در PAY-002 با مجوز جداگانه. |
| Worker | Asynq نامزد صف Redis و backoff؛ outbox PostgreSQL و handler idempotent الزامات طراحی‌اند. [مخزن Asynq](https://github.com/hibiken/asynq) | آزمون lease/رقابت worker، retry واقعی Redis و shutdown بعد از INF-004. |
| Migration | goose با SQL نسخه‌دار و Job یک‌باره؛ pgx به‌عنوان نامزد دسترسی PostgreSQL. [مخزن goose](https://github.com/pressly/goose) | PostgreSQL server و ابزار Go؛ اجرای up/retry/rollback و locking روی DB ساختگی در INF-005. SQLite فقط fixture طراحی است. |

## محدودیت‌های اجرای اولیه

- Go، Docker، MinIO، Redis server و PostgreSQL server/ابزار migration در محیط پیدا نشدند. `psql 16.15` صرفاً کلاینت بود. نسخه‌ها و صحت کتابخانه‌های Go، رفتار DB و صف واقعی در این نشست سنجیده نشدند.
- Sandbox بیرونی زیبال و Verify واقعی Sandbox، ویجت ArCaptcha و Kavenegar بیرونی اجرا نشدند. برای تست تابع سرویس بیرونی باید محیط کنترل‌شده و اجازه لازم فراهم شوند. هیچ پیامک، پرداخت یا انتقال عودت واقعی انجام نشد.
- پذیرش آزمون‌های یکپارچه Go، S3-compatible، Redis/PostgreSQL و Verify Sandbox باز است. کارت در `Blocked` می‌ماند. اثر مستقیم روی INF-002، INF-004، CHAT-003 و PAY-001 طبق وابستگی YAML است؛ INF-005 از مسیر INF-004 نیز وابسته است.

## پیگیری رفع مانع در همان فاز

**نتیجه ۱ دسامبر ۲۰۲۶** یکپارچگی محلی پاس شد. مالک SET-005 را با انتقال Verify واقعی Sandbox زیبال به PAY-002 تأیید کرد.

### برنامه و اجرا

1. بررسی موجودی و آماده‌سازی runtime در مسیر موقت. Go 1.26.8، PostgreSQL سرور 16.15 و Redis 7.0.15 از بسته‌های Ubuntu استخراج شدند. هش بسته‌ها با metadata مخزن APT تطبیق داده شد. MinIO از تگ رسمی `RELEASE.2025-09-07T16-13-09Z` با `go build -trimpath` ساخته شد. هش SHA-256 آرشیو دریافت‌شده `c9598dcce3440977e79f787f2ba0e7e4d92c8d556bd51e7cef3785bafd6635f3` بود. executable ساخت محلی شناسه `DEVELOPMENT.GOGET` دارد. دانلود مستقیم و رجیستری به‌دلیل timeout و HTTP 401/403 عملی نشدند. دریافت بعضی وابستگی‌ها از mirror با verification ماژول تکمیل شد. [تگ رسمی MinIO](https://github.com/minio/minio/releases/tag/RELEASE.2025-09-07T16-13-09Z)، [آرشیو بسته‌های Ubuntu](https://archive.ubuntu.com/ubuntu/).
2. ایجاد Linux network namespace بدون مسیر خروجی و با فقط loopback. PostgreSQL، Redis و MinIO به‌صورت process با کاربر عادی، آدرس 127.0.0.1، تنظیمات نمونه و مسیرهای موقت اجرا شدند. runner از یک محیط تازه و endpointهای ثابت loopback استفاده کرد. بعد از هر اجرا processها متوقف و داده‌های سرورها پاک شدند. هیچ سرویس سیستمی نصب یا تغییر داده نشد.
3. اجرای چهار آزمون با [ماژول Go ایزوله](../harness/spikes/integration/integration_test.go) و [اجرابند محلی](../harness/spikes/run_integration.py). بررسی اولیه TCP آمادگی PostgreSQL را دقیق تشخیص نمی‌داد؛ runner با `pg_isready` اصلاح شد و اجرای مجدد پاس شد.

### شواهد جدید

| آزمون یا فرمان | نتیجه |
|---|---|
| `go mod tidy`، `go mod verify`، `gofmt -l integration_test.go`، `go vet -mod=readonly ./...` و `go test -mod=readonly -c` | موفق. فرمت بدون اختلاف و executable ساخته شد. |
| `TestPostgresGooseApplyRetryAndRollback` | موفق. goose روی PostgreSQL واقعی اعمال نسخه، اجرای مجدد، rollback تراکنش ناموفق و برگشت migration روی schema ساختگی را سنجید. |
| `TestGoWebSocketReconnectAndPostgresReplay` | موفق. Upgrade با Go و coder/websocket، رد اتصال بدون مجوز یا Origin دیگر، بازیابی cursor بعد از reconnect و حذف رویداد خارج از scope. |
| `TestRedisAsynqRetryAndPostgresIdempotency` | موفق. Asynq روی Redis واقعی، retry پس از خطای ساختگی و ورود تکراری job را اجرا کرد. اثر Mock Kavenegar برای هر intent فقط یک بار در PostgreSQL ثبت شد. CAPTCHA نامعتبر و timeout به صف نرسیدند. ورود عادی بدون CAPTCHA انجام شد. |
| `TestGoHTTPUploadPrivateMinIOAndLimit` | موفق. SDK Go روی bucket خصوصی MinIO، ۵۰٬۰۰۰٬۰۰۰ بایت را از مسیر HTTP ثبت کرد. ۵۰٬۰۰۰٬۰۰۱ بایت هنگام stream با ۴۱۳ رد شد. نوع نامعتبر و actor نامجاز رد شدند. دریافت ناشناس ۴۰۳ بود و دریافت امضاشده ۳۰ثانیه‌ای داده نمونه را برگرداند. |
| `run_integration.py` با `--minio` | ۴ تست پاس؛ processهای محلی متوقف شدند و مسیر داده موقت پاک شد. |

این اجرا انتخاب‌های نمونه ADR-16 را برای Go 1.26.8، pgx 5.13.0، goose 3.30.2، coder/websocket 1.8.15، Asynq 0.26.0 و AWS S3 Go SDK 1.117.1 اعتبارسنجی کرد. پین‌های هر کتابخانه فقط برای ماژول spike هستند. تست یک نمونه است و پوشش Nginx، چند replica، سیاست نگهداری و اسکن رسانه را به کارت وابسته واگذار می‌کند. آزمون‌های ارائه‌دهنده از mock موجود استفاده کردند. اتصال به Production، Zibal Sandbox، ArCaptcha بیرونی و Kavenegar بیرونی در اجرا وجود نداشت.

### تکرار آزمون محلی

از ریشه مخزن، مسیر ابزارهای محلی و `BITA_TEST_BIN` را تعیین کنید. `pg_isready` باید در `/usr/bin` در دسترس باشد. برای هر اجرا یک network namespace تازه و کاربر غیر root استفاده کنید. در صورت استفاده از بسته‌های استخراج‌شده، مسیر کتابخانه‌های آن‌ها را در `BITA_FIXTURE_LIBS` بدهید.

```bash
(cd harness/spikes/integration && go test -mod=readonly -c -o "$BITA_TEST_BIN")
sudo unshare --net -- sh -c '
  ip link set lo up
  user=$1
  shift
  exec runuser -u "$user" -- "$@"
' sh "$(id -un)" env "LD_LIBRARY_PATH=${BITA_FIXTURE_LIBS:-}" \
  python3 -B "$PWD/harness/spikes/run_integration.py" \
  --postgres-bin "$BITA_PG_BIN" --postgres-share "$BITA_PG_SHARE" \
  --redis "$BITA_REDIS" --minio "$BITA_MINIO" --test-binary "$BITA_TEST_BIN"
```

برای اجرای کامل، مسیر MinIO لازم است. اگر `--minio` حذف شود، runner به‌صراحت فقط سه آزمون PostgreSQL/Redis را اجرا می‌کند.

### استثنای مصوب مالک

برای اجرای Verify Sandbox، مالک باید جداگانه با تماس آزمایشی به محیط مجاز زیبال با Merchant `zibal`، داده ساختگی، بدون مبلغ یا تسویه واقعی و ثبت نتیجه آن موافقت کند. پس از مجوز، صحت Request/Verify و واحد مبلغ در همان Sandbox ثبت می‌شود. مالک در ۱ دسامبر ۲۰۲۶ آزمون بیرونی را به [PAY-002](tasks/PAY-002.md) موکول کرد. Verify واقعی اجرا نشده است. SET-005 با شواهد آزمون‌های داخلی در وضعیت **Done** است.
