# گزارش تأیید پایان فاز — BITA ENDODONTICS

- شماره و نام فاز اجرایی **۱ — زیرساخت و اسکلت**
- مبنای اجرا [Gate مصوب فاز صفر](PHASE-00-REPORT.md)، [رجیستر](../../docs/OPEN_DECISIONS_FA.md) و [Roadmap](../../docs/ROADMAP_FA.md)
- تاریخ ۱ دسامبر ۲۰۲۶
- Branch `phase/01-foundation`
- Commit range تسک‌ها `6d996d32e0d56e5f722a20c10949a0cc67594d21..9c55a3802c481b730aa32ec5a26ade2f301fd078`
- وضعیت **Approved with Exception**

## ۱. خلاصه خروجی

پنج کارت با شواهد کامل اجرای محلی در Done قرار گرفتند. INF-003 یک pipeline محلیِ آزموده، workflow GitHub Actions و تعریف قواعد محافظت شاخه را تحویل داد. پذیرش hosted آن به انتشار مجاز و اجرای PR آزمایشی در GitHub وابسته است و کارت در Blocked باقی ماند. همه commitها روی شاخه محلی ثبت شدند.

ترتیب اجرا INF-001 → INF-004 → INF-005 → INF-006 → INF-002 → INF-003 بود. ابتدا وابستگی‌های مصوب بررسی شدند. آماده بودن processها، migration و shellها قبل از INF-002 امکان smoke کل استک را فراهم کرد و CI همان مسیر واقعی Compose را به کار گرفت.

## ۲. Taskها

| Task ID | وضعیت | Commit | شاهد پذیرش |
|---|---|---|---|
| [INF-001](../../docs/tasks/INF-001.md) | Done | `af004ad` | npm workspaces و lockfile واحد؛ build مستقل Site/Staff با UI مشترک و ماژول Go مستقل. [ADR-17](../../docs/ADR_PHASE_01_FA.md) |
| [INF-004](../../docs/tasks/INF-004.md) | Done | `8508cd0` | دو process Go و smoke واقعی HTTP/SIGTERM. health مشترک و /api/v1 فقط در API. |
| [INF-005](../../docs/tasks/INF-005.md) | Done | `e17c3bd` | migration نسخه‌دار، retry، seed ساختگی development، readiness واقعی، backup و restore. [شواهد داده](../../docs/DATA_FOUNDATION_FA.md) |
| [INF-006](../../docs/tasks/INF-006.md) | Done | `2828a9d` | دو خروجی مستقل در Chromium، سه عرض، هر دو زبان، ماندگاری زبان و جدایی پنل کارکنان. |
| [INF-002](../../docs/tasks/INF-002.md) | Done | `b7552b2` | Compose سالم از volume تازه، Nginx روی loopback، HTTP/WS/upload و restart. [راهنمای Compose](../../docs/DEVELOPMENT_COMPOSE_FA.md) |
| [INF-003](../../docs/tasks/INF-003.md) | Blocked | `9c55a38` | checks محلی و سناریوی شکست/اصلاح پاس شدند. PR میزبانی‌شده و اجرای قواعد منع ادغام در GitHub هنوز تأیید نشده‌اند. [شواهد CI](../../docs/FOUNDATION_CI_FA.md) |

## ۳. شواهد تست

| فرمان یا بررسی | نتیجه | توضیح |
|---|---|---|
| `npm ci`، `npm run lint`، `npm run typecheck`، `npm test`، `npm run build` | پاس | Node 24.23.0، npm 11.21.3، دو خروجی standalone و ۳ تست locale/cookie/redirect. |
| `go mod verify`، `gofmt -l`، `go test ./...`، `go test -tags foundationdev ./...`، `go vet` و Staticcheck 0.8.2 | پاس | Go 1.26.8؛ حالت معمول و dev، config، health و shutdown. Staticcheck در بررسی نخست دو پیام داخلی را گزارش کرد و پس از اصلاح پاس شد. |
| `go build` برای API و Worker و اجرای دو باینری | پاس | health روی هر process؛ Worker مسیر API ندارد؛ خروج هر دو پس از SIGTERM. |
| `bita-db up/status/seed/prepare`، `pg_dump`، `pg_restore` | پاس | PostgreSQL 16.15، Redis و MinIO واقعی در namespace محلی، up/retry، seed تکراری، رد seed خارج از development و بازگرداندن داده ساختگی به DB مجزا. |
| [smoke Chromium](../../harness/smoke/foundation_browser.py) | پاس | Site/Patient و Staff روی دو loopback جدا. ۳۲۰، ۷۶۸ و ۱۴۴۰ پیکسل؛ RTL/LTR، چهار تب، صفحه‌کلید، فونت محلی، ترجیح زبان و نبود overflow. |
| `docker compose -p foundation-smoke config --quiet` و `up --build --wait` | پاس | Docker 29.1.3 و Compose 2.40.3 در daemon موقت. هشت process سالم و bootstrap با exit صفر. |
| `node scripts/smoke-compose.mjs --project foundation-smoke --restart` | پاس | Host routing، HTTP، WebSocket upgrade/echo، upload خصوصی تا ۵۰٬۰۰۰٬۰۰۰ بایت، رد ۵۰٬۰۰۰٬۰۰۱، تنها پورت منتشرشده Nginx و بقای سه volume پس از restart. |
| `bash scripts/ci.sh frontend`، `backend`، `compose`؛ Actionlint 1.7.12 و schema Ruleset | پاس محلی | pipeline روی داده ساختگی و DB تازه. اجرای دوباره migration صفر تغییر داد. |
| اجرای `scripts/ci.sh frontend` و `required` با fixture شکست و نسخه اصلاح‌شده | نتیجه مورد انتظار | ESLint روی `any` عمدی شکست خورد. gate برای failure/skipped/cancelled/missing رد کرد و با سه نتیجه success پذیرفت. |
| اجرای PR میزبانی‌شده و اجبار ruleset در GitHub | اجرا نشد | شاخه و workflow محلی‌اند. انتشار شاخه و فعال‌سازی قواعد بیرونی در این اجرا انجام نشدند. |

## ۴. بررسی کیفیت و امنیت

آزمون‌ها با fixture ساختگی در namespaceهای محلی انجام شدند. Docker موقت فقط Nginx را روی loopback منتشر کرد و سرویس‌های داخلی روی شبکه خصوصی اجرا شدند. build از مقادیر fixture محیط runtime جدا بود. داده‌ها و کانتینرهای دو پروژه آزمون پس از اجرا پاک و daemon موقت متوقف شد. فایل‌های مرجع و تنظیمات دسترسی مخزن نسبت به Phase 0 حفظ شدند.

## ۵. Migration / API / Eventهای جدید

- `00001_outbox.sql` جدول زیرساخت outbox با کلید یکتای deduplication ایجاد می‌کند. seed توسعه یک ردیف ساختگی و یک شیء خصوصی دارد. rollback policy و restore در [راهنمای داده](../../docs/DATA_FOUNDATION_FA.md) ثبت شده‌اند.
- `GET /livez` و `GET /readyz` برای هر process و `GET /api/v1` برای API. مسیرهای `/api/v1/_foundation/` فقط در build توسعه فعال‌اند و برای تست WS و upload استفاده شدند. رویداد دامنه اجرایی تازه ندارد.

## ۶. موارد Blocked و تصمیم‌های باز

- INF-003 همچنان Blocked است. پیش از اولین Merge باید CI روی یک PR میزبانی‌شده در GitHub اجرا شود، شکست و سپس موفقیت required check ثبت شود و اعمال عملی GitHub Branch Protection روی شاخه مقصد، از جمله منع ادغام در صورت شکست check، تأیید شود. اجرا به مجوز جداگانه برای اقدامات میزبانی‌شده نیاز دارد.
- مسیر `/portal` در اسکلت محلی استفاده شد. انتخاب مسیر یا زیردامنه نهایی طبق OD-01 باز است.
- طبق استثنای Phase 0، Verify واقعی Zibal Sandbox در PAY-002 و پس از مجوز صریح جداگانه مالک انجام می‌شود. در Phase 1 اجرا نشد.

## ۷. بدهی فنی و ریسک‌ها

اسکلت‌ها و مسیرهای smoke را باید در فازهای وابسته با احراز هویت، کنترل مالکیت، policy رسانه و سناریوهای دامنه تکمیل کرد. تعریف Ruleset در فایل محلی موجود است و اثر hosted آن به فعال‌سازی در مخزن بستگی دارد.

## ۸. اثر تصمیم مالک

- مالک فاز ۱ را با استثنای INF-003 پذیرفت و اجرای فاز ۲ را مجاز دانست. الزام پیش از اولین Merge برقرار است.
- وضعیت دسترسی فعلی حفظ می‌شود. Push، Merge، عملیات Production و استفاده از داده واقعی کاربران در این اجرا مجاز نیست.

## ۹. نتیجه Reviewer

بازبینی اجرایی **PASS WITH CONDITIONS**. شرط باقی‌مانده اجرای PR میزبانی‌شده و بررسی گیت ادغام است. بازبینی مستقل در این اجرا انجام نشد.

## ۱۰. تصمیم مالک پروژه

- [ ] تأیید فاز
- [x] تأیید با استثنای INF-003
- [ ] رد و درخواست اصلاح

پنج کارت تکمیل‌شده Done و INF-003 در Blocked باقی می‌مانند. پذیرش فاز ۱ با این استثنا، شرط میزبانی‌شده پیش از اولین Merge را برطرف نمی‌کند. کارت فاز ۲ که مستقیماً به INF-003 وابسته باشد، فقط با شواهد لازم Done می‌شود. اجرای فاز ۲ تا Gate و توقف در Pending Owner Approval مجاز است.

تاریخ تأیید ۱ دسامبر ۲۰۲۶
