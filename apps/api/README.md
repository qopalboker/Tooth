# Backend workspace

Go API و Worker در این ماژول قرار می‌گیرند. هر process در `cmd/` نقطه ورود مستقل دارد. transport و زیرساخت در `internal/` قرار می‌گیرند و ماژول‌های دامنه قراردادهای خود را نگه می‌دارند. نمونه‌های Phase 0 ماژول مستقل `harness/spikes/integration` هستند.

`go run ./cmd/api` و `go run ./cmd/worker` دو process را مستقل اجرا می‌کنند. API روی 127.0.0.1:8080 و Worker روی 127.0.0.1:8081 bind می‌شوند. هرکدام /livez و /readyz دارند و مسیر /api/v1 فقط در API ارائه می‌شود. `BITA_API_ADDR`، `BITA_WORKER_ADDR` و `BITA_SHUTDOWN_TIMEOUT` از محیط خوانده می‌شوند.

منطق دامنه هنگام تحویل هر دامنه در package مستقل زیر internal تعریف می‌شود. transport به قرارداد دامنه وابسته است و runtime ترکیب transport و زیرساخت را انجام می‌دهد.

برای اجرای محلی رسانهٔ چت، `ffprobe` و `ffmpeg` با رمزگذارهای AAC و libopus باید در PATH باشند. Image مشترک Backend هر دو ابزار را دارد. API نوع و مدت ویس را پیش از آماده اعلام کردن آپلود بررسی می‌کند. Worker از PostgreSQL ویس‌های متصل به پیام را برمی‌دارد و نسخه سازگار را کنار فایل اصلی در همان Bucket خصوصی می‌نویسد. هم‌زمانی Worker با قفل ردیف و `SKIP LOCKED` کنترل می‌شود و خطای تبدیل دوباره امتحان می‌شود. مسیر پخش همچنان از API مجاز گفتگو می‌گذرد.
