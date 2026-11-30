# خلاصه معماری اجرایی پیشنهادی

## شکل کلان
- Monorepo با `apps/site` (وب عمومی + پنل بیمار)، `apps/staff` (پنل کارکنان)، `apps/api` (Go API)، `apps/worker` یا process مجزای worker از همان Go codebase، `packages/ui` و `docs/`.
- Backend یک Modular Monolith است؛ ماژول‌ها مرز دامنه/Interface دارند، اما در MVP microservice جداگانه نمی‌شوند.
- PostgreSQL منبع حقیقت؛ Redis برای cache، queue، rate limit و وضعیت کوتاه‌عمر؛ S3-compatible برای فایل خصوصی.

## سرویس‌های Docker Compose
- `site`: Next.js public + patient.
- `staff`: Next.js staff panel.
- `api`: Go REST + WebSocket.
- `worker`: همان image/API codebase با entrypoint جدا برای jobs.
- `postgres`: دیتابیس.
- `redis`: cache/queue.
- `minio`: object storage محلی توسعه.
- `nginx` یا reverse proxy محیط: routing/TLS در staging و production.

در توسعه، فقط سرویس‌هایی که برای workflow لازم‌اند بالا بیایند. دیتابیس، Redis و MinIO روی شبکه داخلی باشند و فقط پورت‌های موردنیاز توسعه به host expose شوند. فایل‌های `.env` هرگز commit نشوند؛ `.env.example` بدون secret نگهداری شود.

## مرزهای دامنه Go
`identity`, `patients`, `staff/access`, `conversations`, `messaging`, `attachments`, `internal-notes`, `appointments`, `availability`, `payments`, `partners/coverage`, `wallet/ledger`, `notifications`, `content`, `analytics`, `audit`.

## جریان اصلی
Homepage → شروع مشاوره → OTP → فرم/رضایت اولیه → Conversation → چت → پزشک: نیاز به مراجعه → انتخاب طرف قرارداد و تأیید دفترچه → Slot Hold و انتخاب زمان → پرداخت زیبال یا مبلغ صفر → AppointmentRequest → تأیید/رد کارمند → Appointment.

## اصول تراکنش
- پیام، پرداخت و درخواست رزرو باید idempotent باشند.
- فایل از مسیر خصوصی object storage ارسال شود؛ WebSocket فقط metadata/event را انتقال دهد.
- رزرو هم‌زمان با DB constraint/transaction/locking مهار شود.
- Wallet ledger فقط بعد از تعیین مالکیت و سیاست مالی ساخته شود؛ ledger append-only باشد.
- هر تصمیم کارمند روی رزرو یا دسترسی حساس AuditLog داشته باشد.
