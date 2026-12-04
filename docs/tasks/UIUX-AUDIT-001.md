# UIUX-AUDIT-001 — ممیزی و اصلاح رابط کاربری نسخه ۱

**وضعیت** Done در دامنه محلی · **شاخه** `phase/07-v1-completion` · **خط مبنا** `ae03277`

- پیش‌نیازهای اجرا `INF-002`، `INF-006`، `AUTH-001` تا `AUTH-006`، `WEB-004`، `APT-002`، `APT-004` و `AUTH-REPAIR-001` در دامنه محلی تکمیل شده‌اند.
- اجرای مجاز شامل رابط عمومی و پنج نقش، شش عرض، دو زبان، تصاویر و آزمون تعاملی با داده ساختگی، اصلاح مشکلات مشاهده‌شده در UI، Regression و یک Commit محلی است.
- استثنای پذیرش Safari بومی در CHAT-005 و Gate سرور در QA-003 مستقل‌اند. تصمیم‌های باز دامنه، دسترسی، محتوا و پرداخت مبنای تغییر رفتار نیستند.
- معیار پذیرش شامل ثبت شواهد خط مبنا پیش از تغییر UI، بازآزمایی اصلاحات و نتیجه واقعی کنترل‌های ساخت و کیفیت است.

## نتیجه ممیزی

[گزارش شدت، اثر، پیشنهاد و تصاویر قبل و بعد](../audits/UIUX-AUDIT-001/README.md) برای همه نقش‌ها و شش عرض، ۷۷۷ ثبت خط مبنا و ۷۸۹ ثبت بازآزمایی دارد. هفت مورد Major رفع شدند. ۴۰۴ انگلیسی سراسری یک مورد Minor باقی‌مانده است. مورد Critical مشاهده نشد.

- استایل‌های مشترک در `packages/ui/styles.css` و کامپوننت‌های پنل، چت و فیلترهای درخواست اصلاح شدند.
- Site در فرم مشاوره، ورود بیمار، انتخاب زمان و مسیرهای جزئیات به‌روزرسانی شد. Staff در سربرگ اعلان، پیوند تقویم، جزئیات چت و پرونده و نشان خوانده‌نشده به‌روزرسانی شد.
- شواهد تصویری و آزمون تکرارپذیر [Playwright](../../harness/smoke/uiux_audit.py) اضافه شدند.
- Migration، API، قرارداد رویداد و مجوز تازه ایجاد نشد.

## Regression و کنترل کیفیت

| آزمون اجراشده | نتیجه |
|---|---|
| `npm run lint`، `npm run typecheck`، `npm test`، `npm run build` | پاس. سه تست locale و Build تولیدی هر دو اپ تکمیل شدند. |
| `go test -mod=readonly -count=1 ./...` و `go test -mod=readonly -count=1 -tags foundationdev -v ./...` | پاس روی PostgreSQL و Redis ساختگی و MinIO موقت. آزمون‌های Restore، رسانه، نحوه ورود توسعه و انتشار و No-show در Chromium پاس شدند. حالت برخط زیبال مطابق شرط آزمون Skip شد. |
| `go test -mod=readonly -race -count=1 -tags foundationdev -run '^(TestAppointmentChangesAndCancellation\|TestCalendarCapacity\|TestLiveChatSimultaneousCreateAndReopen)$' -v ./internal/transport` | پاس. رقابت ظرفیت و پیگیری No-show و بازگشایی/ایجاد هم‌زمان گفتگو. |
| `go mod verify`، `gofmt -l cmd internal`، `go vet -mod=readonly -tags foundationdev ./...`، Staticcheck و `go build -mod=readonly ./cmd/api` | پاس. خروجی gofmt خالی بود. |
| `phase_03_browser.py` و `consultation_browser.py` | پاس. مسیرهای عمومی، RTL/LTR، SEO و هر دو گردش مشاوره با ارائه‌دهنده شبیه‌سازی‌شده. بازآزمایی عمومی Firefox هم پاس شد. |
| `uiux_audit.py --strict` و بررسی متمرکز Playwright | پاس در هر شش عرض و هر دو زبان. Keyboard، فرم، اعلان، ثبت درخواست، فیلتر/حالت خالی تقویم، تأیید بومی کامنت و چت/پیوست بررسی شدند. Firefox ضبط Opus، retry، اتصال مجدد و پخش اصلی و تبدیل‌شده را پاس کرد. |
| `docker compose -p bita-uiux-audit --env-file .env.example config --quiet` و `git diff --check` | پاس. برای اجرای مرورگر از فرایندهای محلی روی loopback استفاده شد. |

در تلاش نخست بازآزمایی هم‌زمان، فضای آزاد MinIO موجب خطای ذخیره‌سازی و اجرای مجدد روی Redis مشترک موجب replay یک fixture شد. اجرای تازه روی tmpfs و DB منطقی جداگانه Redis هر دو مورد را رفع کرد.

آزمون بار کامل k6، ساخت مجدد تصویرهای Compose، Apply عملیاتی، Safari بومی و آزمون ارائه‌دهنده زنده در این ممیزی اجرا نشدند. اسکریپت بار فاز ۶ به شماره‌های آزمایشی متعدد و حساب کارکنان بدون onboarding متکی است. دسترسی توسعه جاری و onboarding طبق AUTH-REPAIR-001 برقرارند. Gateهای قبلی پذیرش انتشار در همین وضعیت باقی می‌مانند. گام بعد در صورت تأیید مالک، رسیدگی مستقل به ۴۰۴ محلی و ادامه UAT مصوب است.
