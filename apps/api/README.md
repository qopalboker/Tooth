# Backend workspace

Go API و Worker در این ماژول قرار می‌گیرند. هر process در `cmd/` نقطه ورود مستقل دارد. transport و زیرساخت در `internal/` قرار می‌گیرند و ماژول‌های دامنه قراردادهای خود را نگه می‌دارند. نمونه‌های Phase 0 ماژول مستقل `harness/spikes/integration` هستند.

`go run ./cmd/api` و `go run ./cmd/worker` دو process را مستقل اجرا می‌کنند. API روی 127.0.0.1:8080 و Worker روی 127.0.0.1:8081 bind می‌شوند. هرکدام /livez و /readyz دارند و مسیر /api/v1 فقط در API ارائه می‌شود. `BITA_API_ADDR`، `BITA_WORKER_ADDR` و `BITA_SHUTDOWN_TIMEOUT` از محیط خوانده می‌شوند.

منطق دامنه هنگام تحویل هر دامنه در package مستقل زیر internal تعریف می‌شود. transport به قرارداد دامنه وابسته است و runtime ترکیب transport و زیرساخت را انجام می‌دهد.

برای اجرای محلی رسانهٔ چت، `ffprobe` و `ffmpeg` با رمزگذارهای AAC و libopus باید در PATH باشند. Image مشترک Backend هر دو ابزار را دارد. API نوع و مدت ویس را پیش از آماده اعلام کردن آپلود بررسی می‌کند. Worker از PostgreSQL ویس‌های متصل به پیام را برمی‌دارد و نسخه سازگار را کنار فایل اصلی در همان Bucket خصوصی می‌نویسد. هم‌زمانی Worker با قفل ردیف و `SKIP LOCKED` کنترل می‌شود و خطای تبدیل دوباره امتحان می‌شود. مسیر پخش همچنان از API مجاز گفتگو می‌گذرد.

## Zibal Sandbox

در API و Worker مقدار یکسان `BITA_PAYMENT_SETTINGS_KEY` را از Secret محیط تأمین کنید. قالب کلید ۳۲ بایت با نمایش hex است. آدرس بیمار برای Callback زیبال باید HTTPS باشد. Compose پیش‌فرض محلی با HTTP برای اجرای برنامه و آزمون‌های داخلی است.

پس از migration نسخه ۲۶، در **Settings → Payment Gateway Settings** با حساب Superadmin مقدار Sandbox برابر `zibal` را ثبت و درگاه را فعال کنید. این گام روی محیط آزمایشی که برای درگاه پیکربندی شده انجام می‌شود. در نصب تازه یا پس از ارتقا، تا ثبت و فعال‌سازی، پرداخت تازه در حالت بسته است. غیرفعال‌کردن درگاه پرداخت تازه را متوقف می‌کند. پیگیری TrackIdهای قبلی تا وقتی Merchant معتبر باقی بماند ادامه دارد. Production قفل است. قرارداد API در [راهنمای API](../../docs/API_V1_CONTRACT_FA.md#rest--تقویم-نوبت-و-پرداخت) آمده است.

پنل اعتبار پیکربندی هر محیط، نیاز به Callback HTTPS و زمان آخرین Verify موفق Sandbox را نشان می‌دهد. زمان ثبت‌شده سابقهٔ Verify است و مشاهده صفحه تماس تازه‌ای با درگاه ایجاد نمی‌کند.

برای اجرای دوباره آزمون رسمی Sandbox با مجوز مستقل مالک، در `apps/api` متغیرهای `BITA_TEST_IDENTITY_DB` و `BITA_TEST_IDENTITY_REDIS` را به PostgreSQL و Redis موقت loopback با داده ساختگی وصل کنید. PostgreSQL آزمایش از نقش `bita_phase2` استفاده می‌کند.

```bash
BITA_TEST_REAL_ZIBAL_SANDBOX=1 go test -mod=readonly -count=1 -run '^TestRealZibalSandboxCheckout$' -v ./internal/transport
```

## Kavenegar SMS

The API uses the existing `BITA_ENABLE_LIVE_IDENTITY_PROVIDERS` switch and
`BITA_KAVENEGAR_TEMPLATE` for OTP. The Worker dispatches event SMS only when
`BITA_ENABLE_LIVE_EVENT_SMS=true` and both `BITA_KAVENEGAR_API_KEY` and
`BITA_KAVENEGAR_SENDER` are supplied. Inject provider configuration through
Backend/Worker environment secrets. The synthetic Compose stack runs offline.
Real SMS to user numbers requires separate owner approval.

Use a Kavenegar service line and a plan supporting duplicate suppression with
`localid`. Leave provider-side automatic resend disabled to preserve BITA's
two-message cap. The Worker retries unconfirmed requests at one, two, four and
eight minute intervals with the same `localid`. Inspect the count of
`patient_sms_jobs` in state `failed` and the age of due pending jobs for
operational monitoring. Provider acceptance records when the provider queued
the message. [Kavenegar duplicate suppression](https://kavenegar.com/webservice-solutions.html)
