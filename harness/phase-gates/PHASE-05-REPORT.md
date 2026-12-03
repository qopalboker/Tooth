# گزارش Gate فاز ۵ — تقویم و پرداخت

- تاریخ ۳ دسامبر ۲۰۲۶
- شاخه محلی `phase/05-calendar-payments` از `a9f3111`، آخرین Commit تأییدشده فاز ۴
- وضعیت **Pending Owner Approval**
- مبنا [Gate مصوب فاز ۴](PHASE-04-REPORT.md)، [مرجع رسمی ۱.۲](../../reference/PRODUCT_REFERENCE_v1.2.md)، [مکمل جاری](../../docs/BITA_PRODUCT_OWNER_DECISIONS_SUPPLEMENT_v1.2.md) و [OD-27 در رجیستر مالک](../../docs/OPEN_DECISIONS_FA.md#od-27--سیاست-نهایی-درگاه-نگهداری-ظرفیت-و-پرداخت-دیرهنگام)

## ۱. نتیجه اجرای OD-27

تصمیم مالک در `93abfde` ثبت شد. زیبال درگاه MVP است و Jibit به توسعه آتی موکول شد. زمان PostgreSQL برای سقف ۱۵ دقیقه ظرفیت و نخستین Redirect داخلی BITA مبناست. پنجره ۱۰ دقیقه‌ای هر تلاش درون سقف درخواست می‌ماند. ظرفیت پس از پایان سقف یا لغو تأییدشده آزاد می‌شود و Verify و Inquiry برای شناسه پیگیری همان تلاش ادامه دارند. [رجیستر](../../docs/OPEN_DECISIONS_FA.md)

PAY-001 مسیر نهایی‌سازی، Redirect داخلی، بازگشت و تلاش مجدد پس از مرور اطلاعات، تاریخچه تلاش‌ها و پیگیری Worker را به برنامه وصل کرد. پرداخت Verifyشده و رزرو دفترچه‌دار به صف مشترک کارکنان می‌روند. PAY-002 نمای تراکنش مبهم، ثبت عودت پرداخت دیرهنگام و اضافی و ثبت دستی نتیجه را تحویل داد. برای هر تلاش مشمول یک مورد عودت ثبت می‌شود و وضعیت آن در جزئیات همان درخواست در پنل بیمار دیده می‌شود. [PAY-001](../../docs/tasks/PAY-001.md) · [PAY-002](../../docs/tasks/PAY-002.md)

## ۲. کارت‌ها و Commitهای محلی

| کارت | وضعیت | Commit مرتبط | پیش‌نیازها و اثر |
|---|---|---|---|
| [APT-001](../../docs/tasks/APT-001.md) | Done | `1bfdca4` | برنامه کاری و مدت‌های مصوب. |
| [APT-002](../../docs/tasks/APT-002.md) | Done | `7abae67` | قفل ظرفیت و تقویم هر پزشک. |
| [APT-003](../../docs/tasks/APT-003.md) | Done | `8f733b3` | مجوز مراجعه، انتخاب زمان و دفترچه، خلاصه و فهرست مستقل بانک. |
| [PAY-001](../../docs/tasks/PAY-001.md) | Done | `fae7bfb` | SET-005 و APT-002 در Done. گردش پرداخت با درگاه ساختگی آزموده شد. |
| [APT-004](../../docs/tasks/APT-004.md) | Ready | `2f2ecce` | APT-003 و PAY-001 در Done. دو شاخه صف از مسیر جدید قابل مشاهده‌اند. تکمیل و پذیرش مستقل کارت، از جمله اتصال به پرونده بیمار، باز است. |
| [APT-005](../../docs/tasks/APT-005.md) | Blocked | `e6bf28f` | گردش تصمیم کارکنان، تغییر زمان و لغو پس از ثبت نهایی وابسته به APT-004 است. |
| [PAY-002](../../docs/tasks/PAY-002.md) | Blocked | `26dd236` | بخش مستقل عودت و نمایش مبهم تحویل شد. APT-005، شاخه OD-03 و Verify واقعی Sandbox باز هستند. |
| [NOTIF-001](../../docs/tasks/NOTIF-001.md) | Blocked | `e92e048` | اعلان گفتگو و بازگشایی تحویل شدند. اعلان درخواست به APT-005 و سیاست اعلان نتیجه/یادآوری بیمار به OD-10 وابسته‌اند. |

## ۳. شواهد آزمون OD-27

| فرمان یا بررسی | نتیجه و دامنه |
|---|---|
| `go test -mod=readonly -count=1 -run '^Test(AppointmentPaymentLifecycle\|CalendarCapacity\|VisitEligibilityAndBookingSummary)$' -v ./internal/transport` از `apps/api` | پاس با PostgreSQL 16 و Redis 7 موقت. آزادسازی ۱۵ دقیقه، مهلت هدایت ۱۰ دقیقه‌ای، Refresh، تلاش و Callback هم‌زمان، مالکیت، لغو صریح، Verify پس از تخصیص مجدد، تاریخچه TrackId و دو مسیر صف بررسی شدند. |
| `go test -mod=readonly -count=1 -run '^TestAppointmentPaymentLifecycle$' -v ./internal/transport` پس از PAY-002 | پاس. تراکنش مبهم، پرداخت دیرهنگام/اضافی، عودت پس از مسدودی، فقدان عودت برای دفترچه، مجوز و CSRF، رقابت دو ثبت نهایی و تبدیل ساعت ویرایش‌شده تهران بررسی شدند. |
| `bash scripts/ci.sh backend`، `go build -mod=readonly ./cmd/...` و `CC=gcc CGO_ENABLED=1 go test -mod=readonly -race -count=1 -tags foundationdev ./...` | پاس. سرویس‌های موقت PostgreSQL، Redis و MinIO فقط روی loopback. تلاش اول با افزودن کتابخانه‌های محلی FFmpeg به مسیر بارگذار رفع شد. |
| `bita-db up` و `bita-db status` روی پایگاه ساختگی | پاس. نسخه ۲۰ با چهار تلاش ساختگی به ۲۱ ارتقا یافت. دو مورد واجد شرایط بازیابی شدند، تاریخچه حفظ شد و اجرای مجدد صفر migration اعمال کرد. |
| `npm run lint`، `npm run typecheck`، `npm test` و `npm run build` | پاس. هر دو رابط build شدند. |
| smoke مرورگر Chromium 158 برای بیمار و کارکنان | پاس با برنامه واقعی Next.js و پاسخ‌های ساختگی API و درگاه، فارسی/انگلیسی، عرض ۳۲۰ پیکسل و دستگاه در Pacific/Honolulu. تأیید پیش از لغو و retry، هشدار پرداخت مبهم، پنهان‌شدن retry پس از Verify در رابط و تاریخ و ساعت پیش‌فرض قابل ویرایش عودت آزموده شدند. |
| `git diff --check` و تطبیق ساختاری Python/PyYAML | پاس. یکتایی OD-27، شناسه و وابستگی کارت‌ها، وضعیت Roadmap و Gate بررسی شدند. |

## ۴. دسترسی، قرارداد و داده

- Migration `00020` شناسه داخلی درخواست، claim ظرفیت و تاریخچه تلاش‌ها را به خلاصه موجود پیوند می‌دهد. Migration `00021` عودت یکتا و سابقه تأیید و ثبت دستی را اضافه می‌کند. API پرداخت و عودت در قرارداد ثبت شده‌اند. [قرارداد API](../../docs/API_V1_CONTRACT_FA.md#rest--تقویم-نوبت-و-پرداخت) · [مدل داده](../../docs/DOMAIN_MODEL_FA.md)
- بیمار فقط سوابق خودش را می‌بیند. صف رزرو برای پزشک، دستیار و منشی طبق نقش تعیین‌شده در دسترس است. شناسه‌های بیرونی و عملیات عودت تابع مجوز فعلی `request.manage` هستند. مبلغ عودت از تلاش Verifyشده استخراج می‌شود. نام نمایش داده‌شده پزشک، `username` موجود در حساب کارکنان است.
- مهلت محلی ظرفیت روی لینک مستقیم یا تب از قبل باز زیبال کنترل بیرونی ایجاد نمی‌کند. Verify قطعی پس از آزادشدن ظرفیت با همان TrackId به تعیین تکلیف مالی می‌رود. استعلام فنی نوشته‌شده در نوبت پیشین ارسال نشده است و اجرای OD-27 به پاسخ آن وابسته نیست. [مستندات زیبال](https://api.zibal.ir/static/helpdocs/ipg.json) · [شواهد PAY-001](../../docs/tasks/PAY-001.md)

## ۵. موارد باز و توقف Gate

- Verify واقعی Zibal Sandbox در این نوبت اجرا نشد. پذیرش آن به مجوز صریح جداگانه مالک و محیط کنترل‌شده وابسته است. پرداخت واقعی، عودت واقعی و تغییر Production انجام نشدند.
- شاخه رد عودت و بازگرداندن/جایگزینی نوبت به APT-005 و تصمیم باز OD-03 وابسته‌اند. تکمیل و پذیرش مستقل APT-004 و اعلان‌های نوبت در کارتی جداگانه باقی‌اند. [Roadmap](../../docs/ROADMAP_FA.md) · [رجیستر](../../docs/OPEN_DECISIONS_FA.md)
- شواهد CI میزبانی‌شده و Branch Protection در INF-003 پیش‌شرط اولین Merge هستند. [INF-003](../../docs/tasks/INF-003.md)

وضعیت Gate **Pending Owner Approval** است. فاز ۶ شروع نشده است.

## پیوست شواهد پیش از OD-27

### پیگیری پس از بررسی مالک در ۳ دسامبر

| فرمان یا بررسی | نتیجه و دامنه |
|---|---|
| بررسی JSON رسمی OpenAPI و مستندات زیبال | هر پنج بخش Request، Start، Callback، Inquiry و Verify بررسی شدند. مستندات به‌تنهایی وضعیت قطعی برای آزادسازی ظرفیت فراهم نمی‌کنند. [OpenAPI زیبال](https://api.zibal.ir/static/helpdocs/ipg.json) |
| `go test -mod=readonly -count=1 -v ./internal/payments` از `apps/api` | پاس با HTTP ساختگی. Inquiry مستقل فقط استعلام می‌کند و سفارش نامنطبق، پاسخ ناقص و خطای زیبال را رد می‌کند. |
| `go test -mod=readonly -count=1 -run '^Test(LiveChatAcrossRealms\|ConversationInboxAndBlock)$' -v ./internal/transport` از `apps/api` | پاس روی PostgreSQL و Redis موقت loopback. Migration و replay آن، مجوز، گیرندگان، بازگشایی، عدم اعلان در پیام عادی و رفع مسدودی، و خواندن مستقل آزموده شدند. تلاش اول با افزودن کتابخانه محلی لازم برای Redis رفع شد. |
| `bash scripts/ci.sh backend` و `go build -mod=readonly ./cmd/...` از `apps/api` | پاس. کد Go، static checks و Build بررسی شدند. |
| `npm run lint`، `npm run typecheck`، `npm test` و `npm run build` | پاس. هر دو رابط build شدند. |
| smoke موقت Playwright و Firefox 159.0 | پاس با پنل واقعی روی loopback، API و WebSocket و اجازه مرورگر ساختگی. رد و پذیرش اجازه، اعلان تکراری، پیام عادی، پیوند مستقیم و فارسی/انگلیسی در عرض ۳۲۰ پیکسل بررسی شدند. صدور اعلان بومی سیستم‌عامل یا مرورگر موبایل بررسی نشد. |
| `git diff --check` و بررسی ساختاری Python/PyYAML | پاس. هشت ردیف فاز ۵، وابستگی‌ها، تصمیم‌های بسته، commitهای کارت و وضعیت Gate تطبیق داده شدند. |

### اجرای ۳ دسامبر

| فرمان یا بررسی | نتیجه و دامنه |
|---|---|
| `go test -mod=readonly -count=1 -v ./internal/payments` از `apps/api` | پاس. Merchant محیط، تبدیل به ریال، تطبیق مبلغ و شناسه، نتیجه معلق، Verify تکراری، timeout، خطای HTTP و رد انتقال HTTP. همه پاسخ‌ها ساختگی بودند. |
| `CC=gcc CGO_ENABLED=1 go test -mod=readonly -race -count=1 ./internal/payments` از `apps/api` | پاس با GCC محلی. تلاش اولیه با GCC خارج از PATH شکست خورد. |
| `bash scripts/ci.sh backend` و `go build -mod=readonly ./cmd/...` از `apps/api` | پاس. gofmt، تأیید ماژول‌ها، آزمون Go عادی و `foundationdev`، vet، Staticcheck 0.8.2 و Build. تلاش اول Staticcheck پس از تنظیم proxy فایل برای cache محلی رفع شد. سرویس‌های آزمون یکپارچه PostgreSQL، Redis و S3 در این نوبت اجرا نشدند. |
| `git diff --check` و بررسی ساختاری با Python و PyYAML | پاس. بسته‌شدن OD-25، یکتایی OD-26 و تطبیق کارت‌ها، وضعیت و وابستگی‌های فاز ۵ بررسی شدند. |

### شواهد تاریخی ۲ دسامبر

| فرمان یا بررسی | نتیجه و دامنه |
|---|---|
| `go test -mod=readonly -count=1 -run '^Test(CalendarCapacity\|StaffClinicSchedule)$' -v ./internal/transport` از `apps/api` | پاس. احراز/CSRF، مدت‌های مصوب، ذخیره رقابتی و نسخه برنامه، ظرفیت مستقل، رقابت برای زمان یکسان و هم‌پوشان، لبه بازه نیمه‌باز، تعطیلی، استراحت، مرز ساعات کار، مدت خدمت و افق ۳۰ روز. |
| `go test -mod=readonly -count=1 -run '^Test(CalendarCapacity\|VisitEligibilityAndBookingSummary)$' -v ./internal/transport` | پاس. اشغال در انتظار و تأییدشده، آزادسازی در رد/لغو/انقضا، انتقال ناموفق و rollback، رد تبدیل Hold منقضی، هر سه نقش مراجعه و رد سوپرادمین، دسترسی مستقیم قبل از مجوز، مالکیت، مسدودی، دو خلاصه و فهرست بانک بدون پیوند به بیمار. |
| `bash scripts/ci.sh backend` و `go build -mod=readonly ./cmd/...` از `apps/api` | پاس. gofmt، تأیید ماژول، Go عادی و `foundationdev`، vet، Staticcheck 0.8.2 و build محلی. |
| `CC=gcc CGO_ENABLED=1 go test -mod=readonly -race -count=1 -tags foundationdev ./...` از `apps/api` | پاس. سرویس‌های موقت PostgreSQL 16، Redis 7 و MinIO روی loopback با داده مصنوعی. |
| `npm run lint`، `npm run typecheck`، `npm test`، `npm run build` | پاس. Node 24.23.0، سه آزمون locale و build هر دو رابط روی dependencyهای محلی. |
| `python3 harness/smoke/clinic_schedule_browser.py` و `python3 harness/smoke/booking_selection_browser.py` با مبدأهای loopback و Chromium | پاس. مرورگر 158.0.8127.107، عرض ۳۲۰ پیکسل، فارسی/انگلیسی و منطقه دستگاه Pacific/Honolulu. فرم تنظیمات و ذخیره رقابتی، اقدام در گفتگو، دو خلاصه و عدم نمایش بانک در پنل بیمار. |
| Smoke مرورگر تقویم با Playwright و دو رکورد ساختگی | پاس. چهار نمای تقویم، زمان `09:00` تهران در دستگاه هونولولو، دو وضعیت و نمایش راست‌به‌چپ در عرض ۳۲۰ پیکسل. |
| `bita-db up` و `bita-db status` روی پایگاه ساختگی | پاس. ارتقای ۱۵→۱۶ با مدت تاریخی ۷۵ و رد نوشتن تازه، ۱۶→۱۷، ۱۷→۱۸ با حفظ دو claim قبلی و صفر migration در replay. |
| دو آزمون `OfflineTests.test_verify_amount_reference_and_repeated_callback` و `OfflineTests.test_verify_timeout_then_late_or_blocked_payment` در `harness.spikes.phase_00` | پاس با mock. تطبیق مبلغ و مرجع، Callback تکراری، timeout، نتیجه دیرهنگام و حساب مسدود در نمونه تست شدند. |
| `docker-compose -p bita-od05-check config --quiet`، تطبیق هشت کارت با Roadmap و Backlog، `git diff --check` | پاس. Compose در حد اعتبارسنجی پیکربندی بررسی شد. |

اجرای اولیه Backend و Chromium به تنظیم سرویس موقت MinIO و کتابخانه‌های محلی نیاز داشت. دو کلید تست کوتاه‌تر از حد API باعث رد پیش از رسیدن به سناریوی موردنظر شدند. آزمون‌های نهایی پس از اصلاح محیط و داده تست اجرا شدند. Verify واقعی Sandbox، گردش نهایی رزرو و عودت، تست اعلان عملیاتی، اجرای سرتاسری Compose و CI میزبانی‌شده در این Gate انجام نشدند.
