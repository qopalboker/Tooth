# رودمپ اجرایی عامل هوش مصنوعی — BITA ENDODONTICS

**نسخه:** ۱.۰  |  **مبنای محصول:** سند مرجع ۱.۲  |  **وضعیت اولیه همه تسک‌ها:** Backlog

## هدف و روش استفاده

این رودمپ برای اجرای مرحله‌ای توسط Coding Agent تهیه شده است. این سند جایگزین مرجع محصول نیست؛ مرجع محصول محدوده و رفتار سیستم را تعیین می‌کند و این رودمپ ترتیب ساخت و معیار Done را مشخص می‌کند.

**قاعده اصلی:** عامل نباید کل پروژه را با یک prompt بسازد. هر بار یک تسک کوچک و قابل‌آزمایش را انتخاب کند، تغییر را پیاده‌سازی کند، تست بگیرد، مستندات را به‌روزرسانی کند و سپس به تسک بعدی برود. در پایان هر فاز یک بازبینی انسانی انجام شود.

## وضعیت‌ها

- `Backlog`: هنوز شروع نشده.
- `Ready`: پیش‌نیازها انجام شده و تصمیم باز مسدودکننده ندارد.
- `In Progress`: در حال اجرا.
- `Blocked`: نیازمند تصمیم/دسترسی/رفع وابستگی.
- `Review`: پیاده‌سازی و تست تمام؛ منتظر بازبینی.
- `Done`: معیارهای پذیرش و تست‌ها تأیید شده‌اند.

## نقشه فازها

| فاز | هدف | خروجی قابل تحویل | Gate انسانی |
|---|---|---|---|
| ۰. تحلیل و آماده‌سازی | کاهش ابهام و قفل‌کردن تصمیم‌ها | ERD، state machine، permission matrix، API/WS contracts، spike و Design System | تأیید معماری و تصمیم‌های مسدودکننده |
| ۱. زیرساخت و اسکلت | راه‌اندازی محیط توسعه و کدبیس | Monorepo، Docker Compose، CI، Go API/Worker، دیتابیس و اسکلت Next.js | اجرای موفق کل محیط از صفر |
| ۲. هویت و پنل‌ها | ورود مستقل و پنل‌های پایه | OTP بیمار، ورود staff، RBAC، پنل‌ها و پرونده بیمار | تأیید ماتریس دسترسی و تجربه پنل‌ها |
| ۳. سایت عمومی و محتوا | انتشار سایت عمومی | Homepage مطابق V6 بدون رزرو، صفحات، CMS، SEO و جذب کاربر | تأیید محتوا/صفحه اصلی/حریم خصوصی |
| ۴. چت و رسانه | ارتباط زنده امن | Conversation، WebSocket، فایل خصوصی، ویس و یادداشت داخلی | تست پذیرش چت و عدم نشت فایل/یادداشت |
| ۵. تقویم و پرداخت | جریان رزرو پس از نظر پزشک | تقویم، طرف قرارداد، Zibal، درخواست نوبت، لغو/تغییر و دفتر مالی | تأیید سیاست پولی و تست Sandbox |
| ۶. کیفیت و انتشار | آماده‌سازی Production | E2E، امنیت، responsive/performance، backup، deployment و آموزش | UAT و اجازه انتشار |
| ۷. توسعه آتی | توسعه خارج از MVP | چندپزشکی، اپلیکیشن/PWA و ویدیو | Scope جدید و ADR مستقل |

## Backlog مرتب‌شده

| ID | فاز | تسک | وابستگی | وضعیت |
|---|---|---|---|---|
| SET-001 | ۰ — تحلیل و آماده‌سازی | [ممیزی مخزن و استخراج الزامات](docs/tasks/SET-001.md) | بدون پیش‌نیاز | Backlog |
| SET-002 | ۰ — تحلیل و آماده‌سازی | [ثبت تصمیم‌های معماری و تصمیم‌های باز (ADR)](docs/tasks/SET-002.md) | SET-001 | Backlog |
| SET-003 | ۰ — تحلیل و آماده‌سازی | [ERD، State Machines و ماتریس مجوزها](docs/tasks/SET-003.md) | SET-002 | Backlog |
| SET-004 | ۰ — تحلیل و آماده‌سازی | [قراردادهای REST و WebSocket](docs/tasks/SET-004.md) | SET-003 | Backlog |
| SET-005 | ۰ — تحلیل و آماده‌سازی | [نمونه فنی پرریسک (Technical Spikes)](docs/tasks/SET-005.md) | SET-004 | Backlog |
| SET-006 | ۰ — تحلیل و آماده‌سازی | [Design System و وایرفریم Responsive](docs/tasks/SET-006.md) | SET-001 | Backlog |
| INF-001 | ۱ — زیرساخت و اسکلت | [ساخت Monorepo و قرارداد Workspace](docs/tasks/INF-001.md) | SET-002, SET-006 | Backlog |
| INF-002 | ۱ — زیرساخت و اسکلت | [Docker Compose توسعه](docs/tasks/INF-002.md) | INF-001, SET-005 | Backlog |
| INF-003 | ۱ — زیرساخت و اسکلت | [CI و کیفیت کد](docs/tasks/INF-003.md) | INF-001 | Backlog |
| INF-004 | ۱ — زیرساخت و اسکلت | [اسکلت Go API و Worker](docs/tasks/INF-004.md) | INF-001, SET-005 | Backlog |
| INF-005 | ۱ — زیرساخت و اسکلت | [PostgreSQL، migration و داده ساختگی](docs/tasks/INF-005.md) | INF-004, SET-003 | Backlog |
| INF-006 | ۱ — زیرساخت و اسکلت | [اسکلت Next.js و Design Tokens](docs/tasks/INF-006.md) | INF-001, SET-006 | Backlog |
| AUTH-001 | ۲ — هویت و پنل‌ها | [ورود بیمار با OTP کاوه‌نگار](docs/tasks/AUTH-001.md) | INF-004, INF-005 | Backlog |
| AUTH-002 | ۲ — هویت و پنل‌ها | [ورود کارکنان و نشست مستقل](docs/tasks/AUTH-002.md) | INF-004, INF-005 | Backlog |
| AUTH-003 | ۲ — هویت و پنل‌ها | [RBAC و Permission Enforcement](docs/tasks/AUTH-003.md) | AUTH-002, SET-003 | Backlog |
| AUTH-004 | ۲ — هویت و پنل‌ها | [پروفایل بیمار و پنل چهار تب](docs/tasks/AUTH-004.md) | AUTH-001, INF-006 | Backlog |
| AUTH-005 | ۲ — هویت و پنل‌ها | [پنل کارکنان و جست‌وجوی کاربران](docs/tasks/AUTH-005.md) | AUTH-002, AUTH-003, INF-006 | Backlog |
| AUTH-006 | ۲ — هویت و پنل‌ها | [پروفایل کامل بیمار و Audit Timeline](docs/tasks/AUTH-006.md) | AUTH-003, AUTH-005 | Backlog |
| WEB-001 | ۳ — سایت عمومی و محتوا | [پیاده‌سازی Homepage مطابق V6 بدون رزرو](docs/tasks/WEB-001.md) | INF-006 | Backlog |
| WEB-002 | ۳ — سایت عمومی و محتوا | [صفحات عمومی خدمات و پزشک](docs/tasks/WEB-002.md) | WEB-001 | Backlog |
| WEB-003 | ۳ — سایت عمومی و محتوا | [مدیریت محتوا در پنل اختصاصی](docs/tasks/WEB-003.md) | AUTH-003, AUTH-005 | Backlog |
| WEB-004 | ۳ — سایت عمومی و محتوا | [دو‌زبانه، SEO و عملکرد](docs/tasks/WEB-004.md) | WEB-002, WEB-003 | Backlog |
| WEB-005 | ۳ — سایت عمومی و محتوا | [تحلیل منبع ورودی و GA4/GSC](docs/tasks/WEB-005.md) | WEB-001, AUTH-001, SET-002 | Backlog |
| CHAT-001 | ۴ — چت و رسانه | [شروع مشاوره و ساخت Conversation](docs/tasks/CHAT-001.md) | AUTH-001, AUTH-004, SET-003 | Backlog |
| CHAT-002 | ۴ — چت و رسانه | [Inbox و مدیریت گفتگو در پنل کارکنان](docs/tasks/CHAT-002.md) | AUTH-003, AUTH-005, CHAT-001 | Backlog |
| CHAT-003 | ۴ — چت و رسانه | [WebSocket، پیام زنده و بازیابی](docs/tasks/CHAT-003.md) | CHAT-001, CHAT-002, SET-005 | Backlog |
| CHAT-004 | ۴ — چت و رسانه | [آپلود خصوصی و پیوست‌ها](docs/tasks/CHAT-004.md) | INF-005, AUTH-003, CHAT-001 | Backlog |
| CHAT-005 | ۴ — چت و رسانه | [ارسال تصویر و ویس در چت](docs/tasks/CHAT-005.md) | CHAT-003, CHAT-004 | Backlog |
| CHAT-006 | ۴ — چت و رسانه | [یادداشت داخلی تیم](docs/tasks/CHAT-006.md) | AUTH-006, CHAT-002 | Backlog |
| APT-001 | ۵ — تقویم و پرداخت | [تنظیم ساعات کاری و استثناها](docs/tasks/APT-001.md) | AUTH-003, SET-003 | Backlog |
| APT-002 | ۵ — تقویم و پرداخت | [تولید Slot و قفل هم‌زمانی](docs/tasks/APT-002.md) | APT-001, INF-005 | Backlog |
| APT-003 | ۵ — تقویم و پرداخت | [قفل دسترسی رزرو و انتخاب طرف قرارداد](docs/tasks/APT-003.md) | CHAT-002, APT-002, SET-002 | Backlog |
| PAY-001 | ۵ — تقویم و پرداخت | [Zibal Adapter و پرداخت امن](docs/tasks/PAY-001.md) | SET-005, APT-002 | Backlog |
| APT-004 | ۵ — تقویم و پرداخت | [ایجاد AppointmentRequest پس از پرداخت/مبلغ صفر](docs/tasks/APT-004.md) | APT-003, PAY-001 | Backlog |
| APT-005 | ۵ — تقویم و پرداخت | [تأیید، رد، لغو و تغییر نوبت](docs/tasks/APT-005.md) | APT-004, AUTH-003 | Backlog |
| PAY-002 | ۵ — تقویم و پرداخت | [کیف پول/دفتر مالی و ledger](docs/tasks/PAY-002.md) | APT-005, SET-002 | Backlog |
| NOTIF-001 | ۵ — تقویم و پرداخت | [اعلان‌ها و یادآوری‌ها](docs/tasks/NOTIF-001.md) | AUTH-001, CHAT-003, APT-005 | Backlog |
| QA-001 | ۶ — کیفیت و انتشار | [تست End-to-End جریان اصلی](docs/tasks/QA-001.md) | CHAT-005, APT-005, PAY-001 | Backlog |
| QA-002 | ۶ — کیفیت و انتشار | [بازبینی امنیت و حریم خصوصی](docs/tasks/QA-002.md) | AUTH-003, CHAT-004, PAY-002 | Backlog |
| QA-003 | ۶ — کیفیت و انتشار | [Responsive، دسترس‌پذیری و عملکرد](docs/tasks/QA-003.md) | WEB-004, AUTH-004, AUTH-005, CHAT-005 | Backlog |
| OPS-001 | ۶ — کیفیت و انتشار | [مانیتورینگ، بکاپ و بازیابی](docs/tasks/OPS-001.md) | INF-002, INF-005 | Backlog |
| OPS-002 | ۶ — کیفیت و انتشار | [استقرار Staging و Production با Docker](docs/tasks/OPS-002.md) | INF-002, INF-003, QA-001, QA-002, OPS-001 | Backlog |
| OPS-003 | ۶ — کیفیت و انتشار | [تحویل، مستندسازی و آموزش](docs/tasks/OPS-003.md) | OPS-002, QA-003 | Backlog |
| FUT-001 | ۷ — توسعه آتی (خارج از MVP) | [چندپزشکی و پزشکان همکار](docs/tasks/FUT-001.md) | OPS-003 و تصمیم محصول جدید | Backlog |
| FUT-002 | ۷ — توسعه آتی (خارج از MVP) | [PWA/اپلیکیشن و ارتباط ویدیویی](docs/tasks/FUT-002.md) | OPS-003 | Backlog |

## ترتیب اجرای پیشنهادی

1. فاز ۰ را کامل کن و تصمیم‌های بازِ لازم برای تسک‌های نزدیک را تعیین تکلیف کن.
2. در فاز ۱ Docker و CI را زود انجام بده تا هر تسک بعدی در محیط تکرارپذیر تست شود.
3. قبل از چت، Auth و RBAC و مدل Conversation را تثبیت کن.
4. چت و رسانه را قبل از پرداخت و رزرو کامل کن؛ چون رزرو از داخل گفتگو و با اقدام پزشک فعال می‌شود.
5. پرداخت و کیف پول را با تصمیم‌های مالی مصوب جلو ببر؛ بخش کیف پول تا تعیین مالکیت و قانون لغو/بازپرداخت نباید ساخته شود.
6. انتشار Production فقط پس از E2E، بررسی امنیت و Restore واقعی Backup.

## تعریف Done برای همه تسک‌ها

- معیارهای پذیرش همان Task Card پاس شده باشند.
- تست مرتبط نوشته و اجرا شده باشد؛ تست اجرا‌نشده موفق اعلام نشود.
- format/lint/typecheck/build مرتبط پاس شده باشد.
- دسترسی Backend و حالت‌های خطا تست شده باشند.
- مستندات و Roadmap به‌روز شده باشند.
- تغییرات در یک commit کوچک و قابل بازبینی ثبت شوند.

## Gateهای غیرقابل عبور بدون تأیید انسانی

- تأیید مدل داده و state machineها.
- تأیید دسترسی دستیار و منشی به پرونده و چت.
- تأیید سیاست مبلغ، لغو، بازپرداخت و مالکیت کیف پول.
- تأیید تنظیمات طرف قرارداد و مدارک لازم.
- تأیید استفاده از داده واقعی، پیامک واقعی، زیبال Production و انتشار نهایی.

## پیوندهای مرجع

- `../AGENTS.md` — قواعد الزامی عامل.
- `PRODUCT_REFERENCE_v1.2.md` — استخراج متنی سند محصول.
- `OPEN_DECISIONS_FA.md` — تصمیم‌های باز.
- `ACCEPTANCE_FA.md` — معیارهای کلی پذیرش.
- `WORKFLOW_FA.md` — گردش کار عامل و promptها.
- `tasks/` — کارت مستقل هر تسک.

> این رودمپ تخمین زمانی ندارد؛ سرعت واقعی به وضعیت مخزن، انتخاب کتابخانه‌ها، کیفیت agent و رفع تصمیم‌های باز وابسته است.