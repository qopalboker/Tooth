# گزارش Gate فاز ۶ — کیفیت و انتشار

- تاریخ ۳ دسامبر ۲۰۲۶
- شاخه محلی `phase/06-quality-release`
- مبنا `0efa853`، commit ثبت تأیید مالک برای فاز ۵ تا OD-30. [Gate فاز ۵](PHASE-05-REPORT.md) · [رجیستر](../../docs/OPEN_DECISIONS_FA.md#تأیید-مالک-برای-عبور-از-gate-فاز-۵)
- بازه commitهای کارت‌ها `0efa853..d643a5e`. گزارش Gate در commit محلی پس از این بازه ثبت می‌شود.
- وضعیت **Pending Owner Approval**

## نتیجه پیش‌پرواز

وابستگی هر شش کارت با Roadmap، Backlog، متن کارت‌ها و وضعیت مبنای تأییدشده تطبیق داده شد. OPS-002 دو پیش‌نیاز مستقیم Blocked دارد. پنج کارت دیگر مستقیم یا از مسیر QA و Restore به OPS-002 وابسته‌اند. هیچ کارت مستقلی واجد شرایط Ready نبود. پیاده‌سازی کارت‌ها در انتظار رفع این وابستگی‌هاست. [Roadmap](../../docs/ROADMAP_FA.md) · [Backlog](../../docs/backlog.yaml)

| کارت | وضعیت | Commit ثبت شواهد | مانع و اثر |
|---|---|---|---|
| [OPS-002](../../docs/tasks/OPS-002.md) | Blocked | `8f8a37c` | INF-003 به CI میزبانی‌شده و Branch Protection وابسته است. CHAT-005 به ضبط و پخش در Safari بومی روی macOS و iPhone وابسته است. نامزد انتشار و Staging آماده نشدند. |
| [OPS-001](../../docs/tasks/OPS-001.md) | Blocked | `4f10ec2` | OPS-002؛ مانیتورینگ، پشتیبان‌گیری و تمرین Restore در Staging در انتظار محیط هدف‌اند. |
| [QA-001](../../docs/tasks/QA-001.md) | Blocked | `8702f66` | OPS-002 و CHAT-005؛ E2E رابط و API روی نامزد انتشار اجرا نشد. |
| [QA-002](../../docs/tasks/QA-002.md) | Blocked | `13e4b57` | OPS-002؛ بررسی امنیت و حریم خصوصی روی نامزد انتشار انجام نشد. |
| [QA-003](../../docs/tasks/QA-003.md) | Blocked | `44fa4b1` | OPS-002 و CHAT-005؛ پذیرش Responsive و دسترس‌پذیری، سنجش عملکرد و تست بار Staging باقی‌اند. معیار کمی تست بار باید در طراحی ثبت شود. |
| [OPS-003](../../docs/tasks/OPS-003.md) | Blocked | `d643a5e` | OPS-002، OPS-001 و QA-001/002/003؛ تحویل، آموزش و UAT امضاشده در انتظار Staging، QA و Restore هستند. |

## شواهد آزمون و کنترل‌های محلی

| فرمان یا بررسی | نتیجه |
|---|---|
| `docker compose --env-file /dev/null -p bita-phase6-preflight config --quiet` و `config --format json` | پاس با Compose v2.40.3. پیکربندی توسعه شبکه داخلی، پورت loopback فقط برای Nginx، Image مشترک با فرمان مجزای API/Worker و ترتیب bootstrap را دارد. سرویس‌ها در این مرحله اجرا نشدند. |
| `bash scripts/ci.sh backend` و `go build -mod=readonly ./cmd/...` از `apps/api` | پاس با Go 1.26.8 و cache محلی. gofmt، تأیید ماژول‌ها، تست، vet، Staticcheck و build بررسی شدند. دو تلاش اولیه Staticcheck به نبود منبع metadata و مسیر cache قابل نوشتن در محیط ایزوله برخورد کردند. اجرای نهایی با proxy فایل محلی و مسیر cache صریح پاس شد. |
| `go test -mod=readonly -count=1 -tags foundationdev -json ./...` از `apps/api` | ۴۹ رویداد pass و ۲۴ رویداد skip و صفر fail. موارد وابسته به PostgreSQL، Redis و S3 ساختگی یا opt-in تماس Zibal Sandbox در این اجرا پوشش داده نشدند. |
| `npm run lint`، `npm run typecheck`، `npm test` و `npm run build` | پاس با Node 24.23.0. سه آزمون locale و build هر دو رابط پاس شدند. |
| تطبیق ساختاری با Python/PyYAML، `git diff --check` و بررسی تاریخچه محلی | ۴۶ شناسه در Roadmap، Backlog و کارت‌ها هم‌خوان‌اند. وابستگی‌های فاز ۶، وضعیت واقعی هر کارت و جدایی commitها بررسی شدند. تغییرات فاز ۶ مستندی‌اند. |

Migration، API و Event تازه‌ای در فاز ۶ ثبت نشد. بررسی مستقل امنیت، Restore، آزمون بار و UAT شواهد پذیرش خود را پس از آماده‌شدن Staging می‌گیرند.

## استثناها و حدود انتشار

- **Blocked** — CI میزبانی‌شده و اثبات Branch Protection پیش‌شرط اولین Merge هستند. آزمون بومی ضبط و پخش Voice در Safari روی macOS و iPhone پیش‌شرط انتشار عملیاتی Voice است. [INF-003](../../docs/tasks/INF-003.md) · [CHAT-005](../../docs/tasks/CHAT-005.md)
- **Deferred** — تکمیل محتوای واقعی OD-17، بررسی حقوقی و تعیین مدت نگهداری OD-19 و تحلیل WEB-005 خارج از اجرای این فازند. Jibit خارج از MVP است. [رجیستر](../../docs/OPEN_DECISIONS_FA.md)
- **Review** — WEB-001 در Review است و فرم عمومی در build عادی غیرفعال است. انتخاب نهایی مسیریابی پنل بیمار در OD-01 باز است و بر پیکربندی مقصد انتشار اثر دارد. [Roadmap](../../docs/ROADMAP_FA.md) · [OD-01](../../docs/OPEN_DECISIONS_FA.md#موارد-واقعاً-باز)
- Push، Merge، عملیات Production، استفاده از داده واقعی بیماران و ارسال پیامک واقعی انجام نشدند. Production زیبال به مجوز مستقل مالک وابسته و غیرفعال است. ارسال پیامک واقعی به کاربران مجوز جداگانه می‌خواهد.

## شواهد Gate انتشار

| پیش‌شرط | وضعیت |
|---|---|
| Image نامزد انتشار، استقرار Staging و smoke | در انتظار OPS-002 |
| Migration و Rollback در Staging | اجرا نشدند |
| QA، تست بار و بازبینی مستقل امنیت | در انتظار Staging و شواهد کارت‌های QA |
| Restore PostgreSQL و اشیای خصوصی | در انتظار OPS-001 |
| UAT امضاشده و تحویل | در انتظار OPS-003 |
| اجازه جداگانه Go-live | در انتظار تکمیل شواهد و تأیید صریح مالک |

گام بعدی فاز ۶ بازبینی مجدد OPS-002 پس از ثبت شواهد INF-003 و CHAT-005 است. معیارهای انتشار در این Gate در انتظار تکمیل‌اند. فاز ۷ در Backlog است و شروع آن به تأیید صریح مالک وابسته است.
