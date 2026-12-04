# گزارش Gate تکمیل نسخه ۱

۴ دسامبر ۲۰۲۶ · شاخه محلی `phase/07-v1-completion` · مبنا `a89c774`

**Pending Owner Approval.** Build عادی و گردش‌های مصوب برای بازبینی و UAT کنترل‌شده آماده‌اند. انتشار عمومی منوط به پذیرش روی سرور منتخب و Voice در Safari بومی است. انتقال بیعانه No-show طبق OD-32 در APT-005 تکمیل شد. [تصمیم‌های مالک](../../docs/V1_OWNER_DECISIONS_FA.md)

## کارت‌ها و Commitهای فاز

| کارت | وضعیت | Commit | تحویل |
|---|---|---|---|
| WEB-001 | Done فنی | `c73c3e4` | فرم عمومی Build عادی، ویجت ArCaptcha و Verify سمت سرور پیش از OTP، حساب و گفتگو و پیوست خصوصی |
| AUTH-004 | Done | `c585b45` | آخرین گفتگو، پیام خوانده‌نشده، نزدیک‌ترین نوبت قطعی، وضعیت درخواست و حساب بیمار |
| AUTH-005 | Done | `b3041b2` | فعالیت امروز، تقویم پیش رو، گفتگوهای اخیر و صف در داشبورد کارکنان |
| AUTH-002 | Done | `ef18442` | فهرست، جست‌وجو، ایجاد، غیرفعال‌سازی و تنظیم رمز تازه توسط سوپرادمین |
| AUTH-006 | Done در دامنه مصوب | `f9591bd` | پیوند پرونده از گفتگوی مجاز، عملیات موجود دستیار/منشی و Timeline صفحه‌بندی‌شده |
| APT-002 | Done | `0f8b194` | داده مجاز بیمار در نمای روز و جست‌وجو، فیلتر و صفحه‌بندی تقویم |
| APT-005 | Done | `5460234` و [تکمیل OD-32](../../docs/tasks/APT-005.md#انتقال-بیعانه-طبق-تصمیم-نهایی-od-32) | سابقه No-show، پیگیری Requests، جایگزینی قطعی با انتقال اتمیک بیعانه و ارجاع به عودت دستی |
| PAY-002 | Done | `3adf9c8` | مشاهده، تأیید، رد و ثبت عودت دستی برای هر چهار نقش مجاز و بازآزمایی واقعی Sandbox |
| APT-004 | Done | `9a0d2e0` | صفحه‌بندی و فیلتر سمت سرور برای صف، سوابق پرونده، نوبت و تغییر/لغو |
| QA-001 | Done محلی | `cad8288` | Regression، اصلاح آزمون ارتقای SMS و پوشش مرورگری Build عادی |
| QA-003 | Blocked در پذیرش | `cde8ae4` | مقایسه ۱۰۰ کاربر، آزمون رقابتی و Responsive. Safari بومی و تطبیق سرور باقی است. |

Commit پایانی `docs: record version one completion gate` این گزارش، تصمیم‌های مستقل مالک و وضعیت جاری Roadmap را ثبت می‌کند. [Roadmap و کارت‌ها](../../docs/ROADMAP_FA.md)

### وضعیت کل نسخه ۱

| وضعیت | کارت‌ها |
|---|---|
| Done فنی یا محلی | SET-001 تا SET-006، INF-001 تا INF-006، AUTH-001 تا AUTH-006، WEB-001/002/004، CHAT-001/002/003/004/006، APT-001/002/003/004/005، PAY-001/002/003، NOTIF-001، OPS-001/002، QA-001/002 |
| Blocked در پذیرش | CHAT-005 برای Safari بومی، QA-003 برای UAT عملکرد و Safari، OPS-003 برای پذیرش و تحویل سرور |
| Deferred | WEB-005 و Analytics، محتوا و موارد حقوقی/Retention طبق OD-17/19، Hosted CI و Branch Protection طبق OD-31 |
| Out of Scope نسخه ۱ | WEB-003، CMS/Blog، Jibit، FUT-001، FUT-002 و عملیات Production |

## شواهد آزمون

| فرمان یا سناریو | نتیجه مشاهده‌شده |
|---|---|
| `npm run lint`، `npm run typecheck`، `npm test`، `npm run build` | موفق. سه آزمون locale و Build عادی Site و Staff. |
| `go test -mod=readonly -count=1 -tags foundationdev -v ./...` | موفق. هویت و مجوز، گفتگوی تکراری و بازگشایی، فایل/Voice، Block/Unblock، ظرفیت، تأیید/رد/تغییر نوبت، No-show، Refund و Kavenegar Mock. Restore مقصد خالی PostgreSQL و بایت و نوع محتوای فایل خصوصی پاس شد. |
| `go test -mod=readonly -race -count=1 -tags foundationdev -run '^(TestAppointmentChangesAndCancellation|TestCalendarCapacity|TestLiveChatSimultaneousCreateAndReopen)$' -v ./internal/transport` | موفق. رقابت No-show یک جایگزین قطعی و یک تعارض داد و نوبت‌های سابق حفظ شدند. |
| `go mod verify`، `gofmt -l cmd internal`، `go vet -mod=readonly -tags foundationdev ./...`، Staticcheck، `go build -mod=readonly ./cmd/...` | موفق. خروجی gofmt خالی بود. |
| `phase_03_browser.py`، `consultation_browser.py`، `phase_04_browser.py` | CTA و فرم در فارسی/انگلیسی، ۳۲ دندان دائمی و گزینه نامشخص، مشاوره با فایل در هر دو زبان و بدون فایل، ترتیب CAPTCHA/OTP/آپلود، retry، هدایت تکراری و چت/پیوست خصوصی پاس شدند. ویجت/OTP در گردش مرورگر کنترل‌شده بودند. |
| ArCaptcha واقعی در API عادی و مرورگر | API با کلید عمومی آزمون توکن درست را پذیرفت، توکن نامعتبر را رد کرد و OTP قبل از Verify معتبر مسدود بود. ویجت واقعی نمایش داده شد و سرویس ایجاد چالش را برای کلید آزمون روی میزبان محلی با ۴۰۴ رد کرد. کلید ثبت‌شده دامنه در UAT باقی است. [راهنمای ArCaptcha](https://github.com/arcaptcha/arcaptcha-docs/blob/main/versioned_docs/version-4.0.0/installation.md) |
| `booking_selection_browser.py --width 320` و `--width 1440` و آزمون‌های مرورگر محلی | ثبت رزرو دفترچه‌دار از پنل، مدیریت حساب کارکنان و نوبت جایگزین No-show از Requests بیمار با تأیید مستقیم پاس شدند. |
| `BITA_TEST_REAL_ZIBAL_SANDBOX=1 go test -mod=readonly -count=1 -run '^TestRealZibalSandboxCheckout$' -v ./internal/transport` | Verify موفق، حالت مبهم، پرداخت دیرهنگام و Callback تکراری پاس شدند. پرداخت دیرهنگام یک Refund دستی و صفر نوبت جدید داشت. |
| Build عادی، مرورگر و Sandbox پشت HTTPS محلی | دکمه UI درگاه واقعی Sandbox را باز کرد. پرداخت آزمایشی Verify شد و UI یک درخواست در انتظار تأیید نشان داد. رسیدن خودکار مرورگر از درگاه به Callback محلی مشاهده نشد. بازآزمایی صریح Callback از نشست همان بیمار با دو پاسخ ۳۰۳ موفق بود. گردش Callback ارائه‌دهنده در آزمون Go مستقل پاس شد. |
| `phase_06_ui.py` در Chromium و Firefox و `phase_04_voice.py --browser firefox` | دسکتاپ، تبلت و موبایل ۳۲۰/۷۶۸/۱۴۴۰ و RTL/LTR پاس شدند. ضبط Opus، آپلود، پخش فایل اصلی و تبدیل‌شده و reconnect در Firefox پاس شد. Chromium محلی از getUserMedia خطای NotSupportedError داد. Safari بومی اجرا نشد. |
| `docker-compose -p bita-v1-isolated --env-file .env.example config --quiet`، `bita-db prepare/status/up` | اعتبارسنجی Compose و سلامت API/Worker و هر دو رابط روی محیط مستقل پاس شد. schema به ۲۸ رسید و اجرای migration دوباره صفر تغییر داشت. اجرای کانتینری کامل روی سرور منتخب باقی است. |

## بار و رقابت

`k6 run --out json=<metrics.json.gz> harness/load/phase6.js` در پروفایل mixed با ۱۰۰ VU، ۶۰۲ ثانیه بار ثابت و ۱۰۰ اتصال باز WebSocket پاس شد. throughput هر دو اجرا ۶۸٫۷۴ درخواست بر ثانیه و خطا و Timeout صفر بود. میانگین/p95/p99 از ۶٫۷۶/۲۵٫۰۴/۳۹٫۸۷ به ۷٫۹۶/۲۹٫۱۹/۴۵٫۳۴ میلی‌ثانیه رسید. `psql -f harness/load/verify.sql` تعداد ۸۰ درخواست معتبر، ۸٬۲۴۶ پیام و ۲٬۲۲۸ پیوست متصل و صفر هم‌پوشانی را تأیید کرد.

پروفایل race یک رزرو، ۹۹ تعارض، یک رکورد معتبر و صفر هم‌پوشانی و Timeout داد. زمان batch از ۳۱۸ به ۷۳۵ میلی‌ثانیه رسید. آزمون race نسخه ۱ هم‌زمان با سایر آزمون‌ها انجام شد. [خط مبنا](../../docs/PERFORMANCE_PHASE_06_FA.md) · [جزئیات بازآزمایی](../../docs/tasks/QA-003.md)

## Migration، API و رویداد

- `00028_no_show_followups.sql` وضعیت `no_show` و ارتباط یکتای نوبت اصلی با پیگیری، جایگزین یا عودت را اضافه می‌کند. قید هم‌پوشانی PostgreSQL همچنان مرجع ظرفیت است.
- `00029_no_show_deposit_transfers.sql` پیوند یکتای پرداخت اصلی و عملیات ممیزی به نوبت جایگزین را ثبت می‌کند. شواهد پذیرش محلی OD-32 در کارت APT-005 آمده‌اند.
- مسیرهای جدید شامل خلاصه گفتگو و نوبت بعدی بیمار، Agenda کارکنان، فهرست حساب‌های کارکنان، جزئیات تقویم، No-show follow-ups، صف رزرو صفحه‌بندی‌شده و تاریخچه‌های فیلترشده هستند. مسیر Timeline پارامتر بخش و cursor گرفت. مسیرهای قبلی رزرو و تاریخچه برای مصرف‌کنندگان موجود برقرارند.
- ثبت No-show و تغییر پیگیری از نوع رویداد موجود `appointment_request.changed` استفاده می‌کنند. تغییر زمان قطعی منبع رویداد پیامک `time_changed` است. انواع رویداد جدید اضافه نشدند. انتقال وجه عودت دستی خارج سامانه باقی است.

## موارد باقی‌مانده و شدت

| شدت | مورد | اثر بر انتشار |
|---|---|---|
| بالا | حل چالش ArCaptcha با کلید دامنه و گردش واقعی OTP روی سرور منتخب آزموده نشد. | شرط پذیرش مسیر عمومی روی دامنه واقعی است. SMS واقعی با مجوز مستقل مالک. |
| بالا | ضبط و پخش Safari بومی در macOS و iPhone اجرا نشد. | شرط پذیرش Voice و تحویل نهایی است. Voice فعال است. |
| متوسط | باینری Chromium محلی در ضبط میکروفون ساختگی NotSupportedError داد و بازگشت خودکار مرورگر از Sandbox به loopback مشاهده نشد. | روی Chromium عادی و Callback HTTPS سرور منتخب بازآزمایی شوند. |
| متوسط | p95 و زمان batch ظرفیت نسبت به فاز ۶ افزایش داشتند. صحت ظرفیت و نرخ درخواست حفظ شدند. | تطبیق آستانه و بار با محیط منتخب در UAT. |

## پذیرش نهایی روی سرور منتخب

1. مالک مسیریابی OD-01 و مبنای نسخه را تعیین کند. روی سرور منتخب، TLS، Origin/کوکی، اجرای Compose، Migration، Backup/Restore و Rollback با داده ساختگی بررسی شوند.
2. کلید ArCaptcha متصل به دامنه و جریان فرم، کپچا، OTP، گفتگوی تازه/تکراری و فایل از دستگاه واقعی بررسی شوند. Sandbox Verify و بازگشت خودکار مرورگر با Callback HTTPS سرور تکرار شوند.
3. Voice روی Safari بومی در macOS و iPhone با اجازه و رد میکروفون، ضبط تا سقف مصوب، ارسال خصوصی و retry، پخش inline فایل اصلی و تبدیل‌شده، قطع/اتصال و تعامل در Safe Area و صفحه‌کلید واقعی آزموده شود.
4. نتیجه UAT، آموزش و تحویل دسترسی‌ها در OPS-003 ثبت شوند. Push، Merge، Production Deploy، فعال‌سازی واقعی زیبال و ارسال پیامک واقعی به تأیید مستقل مالک نیاز دارند.

## تکمیل OD-33

| کارت | Commit محلی | شواهد |
|---|---|---|
| INF-002 | `56d8b83` | `docker compose up -d --build` روی Docker Engine 29.1.3 و Compose 2.40.3 با Volumeهای خالی. هشت سرویس Healthy و `bootstrap` با خروج ۰. خطای واقعی SQL در پروژهٔ ساختگی مستقل، خروج ۱ و توقف شروع API، Worker و Nginx را نشان داد. داده PostgreSQL، Redis، MinIO و کلیدها در Down/Rebuild حفظ شدند. [گزارش کارت](../../docs/tasks/INF-002.md) |
| AUTH-001 | `740a0fe` | Migration ۳۰، چرخش ArCaptcha روی همان API، کنترل Superadmin، CSRF، Audit، رمزنگاری و رد ثبت عمومی بدون Verify. موفقیت و خطای ارائه‌دهنده با Mock آزموده شد. [گزارش کارت](../../docs/tasks/AUTH-001.md) |
| PAY-003 | `ebd9385` | وضعیت اعتبار هر محیط و تاریخ آخرین Verify Sandbox در پنل. آزمون‌های آداپتور، کنترل Production و مرورگر پاس شدند. [گزارش کارت](../../docs/tasks/PAY-003.md) |
| OPS-002 | `06b2e6f` | `bitaendo.ir` در نمونه انتشار و TLS هر دو میزبان با دامنه و گواهی ساختگی. پیکربندی انتشار از S3 خصوصی، مبدأ زمان اجرا و Job یک‌باره استفاده کرد. [گزارش کارت](../../docs/tasks/OPS-002.md) |
| QA-001 | Commit گزارش نهایی این بخش | Build پاک، Smoke همراه Restart، Chromium ورود دو پنل و تنظیمات، آزمون SEO شش‌حالته، Backend کامل با PostgreSQL/Redis/MinIO موقت، Backup/Restore و Chromium No-show پاس شدند. [گزارش کارت](../../docs/tasks/QA-001.md) |

فرمان راه‌اندازی محلی در [README](../../README_FA.md#راهاندازی-محلی-با-docker) و راه‌اندازی TLS در [راهنمای انتشار](../../docs/RELEASE_PHASE_06_FA.md#دامنه-و-tls) مستند است. پاسخ تنظیمات ArCaptcha فقط وضعیت و کلید عمومی در مسیر ویجت را منتشر می‌کند. پاسخ زیبال فراداده ثبت و شواهد Sandbox را برمی‌گرداند. رویداد دامنه تازه‌ای در OD-33 اضافه نشد.

تأیید نهایی در وضعیت **Pending Owner Approval** باقی است. تهیه حساب نخست عملیاتی، DNS و TLS واقعی، Verify ArCaptcha با کلید دامنه، اجرای دوباره آزمون برخط Sandbox، پذیرش Safari و UAT روی سرور منتخب باقی مانده‌اند. همه عملیات این نوبت محلی و آزمایشی بودند و Volumeهای پروژه حفظ شدند.

## بسته مستقل اصلاح ورود و دسترسی آزمایشی

[AUTH-REPAIR-001](../../docs/tasks/AUTH-REPAIR-001.md) در دامنه محلی Done است. مدیریت حساب کارکنان و onboarding در `84c9b85` و Seed و Mockهای مستقل توسعه و Bootstrap انتشار در `418a00c` ثبت شدند. آزمون‌های API و Chromium برای پنج نقش، تغییر اجباری رمز، ثبت Audit، OTP و CAPTCHA پاس شدند. آزمایش باینری انتشار با دیتابیس ساختگی، رد تنظیمات Mock و Bootstrap یک‌بارمصرف را تأیید کرد.

راه‌اندازی Compose با تصویرهای محلی آزمون، restart، بازسازی کانتینرها و بقای حساب‌ها، رمز جدید و گفتگوها را تأیید کرد. Build کانتینری کامل از صفر به‌دلیل محدودیت فضای دیسک تکمیل نشد. Codespaces آنلاین و سرویس‌های زنده در دامنه اجرای محلی نبودند. وضعیت Gate **Pending Owner Approval** است.
