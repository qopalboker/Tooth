# SET-004 — قرارداد طراحی REST و WebSocket

مبنای دسترسی [ماتریس SET-003](DOMAIN_MODEL_FA.md) و مبنای رفتار [ADRها](ADR_PHASE_00_FA.md) است. [schemaهای JSON](API_V1_SCHEMAS.json) انواع مشترک و payloadهای پرریسک را مشخص می‌کنند. نام مسیرها، فیلدها و رویدادها پیشنهاد جمع‌بندی‌شده برای پیاده‌سازی بعد از Gate هستند.

## قواعد مشترک

- مسیر REST با `/api/v1` آغاز می‌شود. JSON با UTF-8 و فیلدهای `snake_case`. شناسه داخلی opaque، تاریخ RFC 3339، زمان absolute و نمایش `Asia/Tehran`. مبالغ integer و به تومان. صفحه‌بندی با `limit` و cursor نامفهوم برای کلاینت که به actor، scope و فیلتر وابسته است. خروجی لیست `{items,next_cursor}` است. فیلد نامعتبر یا خارج از schema رد می‌شود.
- realmهای `patient` و `staff` با Cookie امن host-only و نشست‌های مجزا؛ هیچ نشست کارکنان در realm بیمار یا بالعکس معتبر نیست. OD-01 تعیین host پنل بیمار را باز می‌گذارد. JSON mutation مبتنی بر Cookie با Origin allowlist و CSRF معتبر. WebSocket با Auth/Origin و مجوز جاری. خطاهای عمومی شناسه request تصادفی دارند؛ پاسخ/هدرهای حساس `Cache-Control: no-store` دارند.
- `P` نشست بیمار؛ `P+` بیمار فعال؛ همیشه مالکیت مستقیم یا از رابطه معتبر. `S` نشست فعال کارمند و capability/دامنه مشخص. دسترسی با عنوان نقش استنتاج نمی‌شود. `C` مجوز موقت draft/challenge، کوتاه‌عمر و مقید به مرحله و مبدأ؛ `A` عمومی با نرخ‌دهی؛ `I` callback ورودی که هیچ مجوز کاربری یا اثر مالی مستقیم ندارد.
- پاسخ خواندن `200`، ثبت resource تازه `201` یا پذیرش ناهم‌زمان `202`، عملیات موفق بدون body `204`. `K` یعنی `Idempotency-Key` لازم است؛ سرور actor/realm یا draft، شناسه عملیات canonical و hash payload را ذخیره می‌کند. همان کلید و payload نتیجه اولیه را می‌دهد، تغییر payload `409 idempotency_conflict` است. قبل از بازگرداندن replay مجوز و scope فعلی دوباره سنجیده می‌شوند. `V` یعنی نسخه منبع باید match شود. Retry از timeout با همان کلید است. قید دامنه حتی بعد از انقضای کلید اثر مالی/پیام تکراری را منع می‌کند.
- خطاها با `{error:{code,request_id,field_errors?}}`. `400 invalid_request` برای parse/schema، `401 unauthenticated`، `403 forbidden | account_blocked | visit_required | csrf_failed`، `404 not_found` برای منبع غایب یا بیرون scope، `409 stale_version | slot_unavailable | invalid_transition | idempotency_conflict`، `410 challenge_expired | cursor_expired`، `413 file_too_large`، `415 unsupported_media`، `422 invalid_input | captcha_required | captcha_failed | otp_invalid | attachment_not_ready`، `429 rate_limited` با Retry-After و `503 upstream_unavailable`. شاخه OD-28 برای تداوم مسدودی وضعیت `waiting_unblock` را ثبت می‌کند. کد، بدون اطلاعات هویتی برای ترجمه UI کافی است.
- GET بدون اثر جانبی، PUT idempotent بر اساس مقدار و نسخه، DELETE تکرارپذیر با مجوز و key در ردیف مربوط. قرارداد event ستون «اثر» در رویداد ماندگار فقط پس از commit است. خطاهای عمومی بالا در همه ردیف‌ها برقرارند و جدول شرط‌های اختصاصی را ذکر می‌کند. فهرست‌ها projection مجاز می‌دهند و محتوا/اسناد خصوصی در پاسخ یا event غیرمجاز نمی‌آیند.

## REST — هویت و لندینگ

| روش و مسیر | دسترسی و ورودی → خروجی | retry، خطا یا اثر |
|---|---|---|
| GET /public/consultation-captcha | A، میزبان بیمار → `site_key` | فقط کلید عمومی اجرای چالش. مقدار خالی در حالت تنظیم‌نشده، با `no-store`. |
| GET /staff/settings/arcaptcha | S، فقط Superadmin → `version`، `status`، `verification`، `key_available` | پاسخ بدون کلیدهای ارائه‌دهنده، با `no-store`. |
| PUT /staff/settings/arcaptcha | S، Superadmin، CSRF و نسخه → وضعیت جاری | `site_key` و `secret_key` برای ثبت/تعویض، یا `clear: true` برای پاک‌کردن. تعویض در تراکنش، ثبت اقدام‌کننده و نسخه، و بازنشانی نتیجه بررسی. |
| POST /staff/settings/arcaptcha/check | S، Superadmin، CSRF، `version` و `captcha_token` → وضعیت جاری | درخواست Verify با چالش یک‌بارمصرف و نرخ‌دهی. فقط نتیجه محدود ثبت می‌شود. هیچ OTP یا draft برای این مسیر ایجاد نمی‌شود. |
| POST /public/consultation-drafts | A، JSON خالی → draft_id، draft credential محدود، expires_at | K، فقط فراداده فرایند. فرم و فایل در مرورگر تا ۱۵ دقیقه باقی می‌مانند. |
| POST /public/consultation-drafts/{id}/captcha | C، نسخه/تأیید مرحله، mobile و captcha_token → verification_expires_at | K، اعتبارسنجی provider با timeout و اثبات مقید به draft/موبایل. داده فرم و شماره خام در draft ذخیره نمی‌شوند. |
| POST /public/consultation-drafts/{id}/otp | C، mobile → challenge_id، expires_at | K، مجوز کپچای همان draft و شماره لازم است. binding و محدودسازی از داده مشتق‌شده استفاده می‌کنند. ارسال مجدد به مجوز معتبر و نرخ‌دهی وابسته است. |
| POST /public/consultation-drafts/{id}/complete | C، challenge_id، otp، mobile، first_name و last_name → نشست بیمار | K، OTP مقید به draft/purpose و موبایل و پیش‌شرط ثبت بیمار است. نام حساب موجود حفظ می‌شود. ثبت رضایت و ایجاد یا هدایت Conversation پس از نشست در `/patient/consultations` انجام می‌شود. نبود پیکربندی معتبر کپچا، تمام مسیرهای draft را با 503 می‌بندد. SMS واقعی به تنظیم و مجوز کاوه‌نگار وابسته است. |
| POST /public/login/otp | A؛ mobile → challenge_id، expires_at | K؛ نرخ‌دهی بر اساس موبایل/IP؛ بدون کپچا و بدون افشای وجود حساب. |
| POST /public/login/verify | C؛ challenge_id و otp → نشست بیمار یا proof یک‌بارمصرف تکمیل پروفایل | K؛ چالش ورود عادی قابل مصرف در لندینگ نیست. proof فقط بعد از OTP معتبر و فقط برای نام حساب تازه. |
| POST /public/login/profile | C؛ proof و first_name/last_name → نشست بیمار | K؛ در رقابت روی موبایل یکتا، نام حساب موجود بازنویسی نمی‌شود. |
| POST /staff/session | S realm anonymous؛ username/password از panel → Cookie و نمای حساب | نرخ‌دهی، پاسخ خطای یکنواخت و Audit امنیتی با داده حداقلی. retry تابع اعتبارسنجی و محدودیت است. |
| DELETE /{realm}/session | P یا S همان realm → 204 | idempotent؛ نشست جاری باطل می‌شود. |
| GET /{realm}/me | P یا S → نمای حساب، وضعیت و capabilityهای مجاز UI | account_blocked برای دسترسی خواندنی خود خطا نیست. |
| PATCH /patient/me | P+؛ first_name/last_name، has_booklet یا locale از فیلدهای مجاز → پروفایل | K,V؛ تغییر locale برای حساب مسدود در ترجیح محلی مستقل از تغییر پروفایل قابل ارائه است. محدوده ویرایش پروفایل در مسدودی تابع گردش مصوب. |
| PATCH /staff/me/preferences | S؛ locale یا تنظیم اعلان مجاز → تنظیم جاری | K,V؛ ترجیح کاربر ذخیره می‌شود. |
| GET /staff/patients | S؛ فیلتر و cursor → projection داده پایه مجاز | OD-06/07 در فیلدها/دامنه دستیار و منشی. |
| GET /staff/patients/{id} | S؛ بیمار → projection مستقل هر بخش پرونده | داده چت/رسانه بدون capability مربوط حذف می‌شود. |
| PUT /staff/patients/{id}/block-state | هر چهار نقش؛ blocked boolean → وضعیت فعلی | K,V؛ لغو و عودت در تراکنش، خروجی برای کارمند بدون داده نامجاز. تغییر خود وضعیت حساب وارد Audit و تاریخچه نمی‌شود. رخدادهای نوبت/گفتگو داده حداقلی دارند. |

## REST — گفتگو، پیوست، پرونده

| روش و مسیر | دسترسی و ورودی → خروجی | retry، خطا یا اثر |
|---|---|---|
| POST /patient/consultations | P+؛ tooth_selection، tooth_ids، issue_type، شرح/رضایت مصوب → ConsultationOutcome | K؛ created یا redirected؛ در ایجاد واقعی `conversation.created`. ایجاد و هدایت متنی در CHAT-001 و اتصال پیوست در CHAT-004 است. |
| GET /{realm}/conversations و GET /{realm}/conversations/{id} | P مالک حتی مسدود یا S با scope → لیست/نمای Conversation | فیلتر status، cursor؛ عنوان و آخرین زمان فقط در scope. |
| GET /staff/conversations/assignees | S با `conversation.assign`؛ حساب‌های فعال پزشک، دستیار و منشی | فقط شناسه، نام کاربری و نقش گزینه‌ها. |
| PUT /staff/conversations/{id}/assignee | S با `conversation.assign`؛ `assignee_id` → `204` | K در scope کارمند و گفتگو. تغییر واقعی سابقه و `conversation.assignment.changed` ایجاد می‌کند. خروجی بدون اطلاعات گفتگو است. |
| GET /{realm}/conversations/{id}/messages | P مالک یا S دارای read → تاریخچه حداکثر ۴۰ پیام با `before_seq` یا `after_seq` | بازیابی از PostgreSQL؛ Reply/attachment فقط در scope؛ صفحه کلاینت بر مبنای seq ادغام می‌شود. |
| POST /{realm}/conversations/{id}/messages | P+ مالک یا S با send مجاز → MessageOutcome | `Idempotency-Key` برابر `client_message_id` از نوع UUID؛ تولید message.created و در بازگشایی واقعی conversation.reopened. اگر redirect، پیام ثبت نمی‌شود و کلاینت draft را برای مقصد نگه می‌دارد. |
| PUT /{realm}/conversations/{id}/read | P مالک یا S با read → through_seq جاری و badge actor | مقدار یکنواخت max؛ conversation.read.changed فقط در صورت پیشرفت به actor خودش. |
| POST /{realm}/conversations/{id}/close | P+ مالک یا S با close مجاز → closed | K,V؛ conversation.changed. حدود بستن برای کارمند با OD-06/07. |
| GET، PUT /staff/conversations/{id}/visit-eligibility | پزشک، دستیار یا منشی. GET فهرست پزشکان فعال برای انتخاب و وضعیت ثبت را می‌دهد. PUT با `doctor_id` و `version` گفتگو، `id` مجوز و `conversation_id` را می‌دهد. | K,V و CSRF در PUT. ثبت مجوز، ممیزی و `conversation.changed` در یک تراکنش. |
| POST /{realm}/conversations/{id}/uploads | P+ یا S با مجوز بارگذاری؛ `filename`، `byte_size`، `mime_hint` و `purpose` اختیاری → شناسه، مقصد خصوصی و انقضا | K؛ `purpose: "message"` برای پیام عادی و `"initial"` پیش‌فرض سازگار با فرم است. مجوز کوتاه‌عمر به همان فرستنده، گفتگو و هدف مقید است. retry با همان کلید و داده همان شناسه را می‌دهد. |
| PUT /{realm}/uploads/{id}/content | actor احرازشده و مجوز موقت bind شده، stream → 202 آماده پس از اعتبارسنجی | محدودیت بایت، تشخیص MIME از محتوا و staging خصوصی. ویس فقط برای `message` و پس از سنجش مدت در سرور پذیرفته می‌شود. `422 voice_too_long` برای بیش از پنج دقیقه و `415 unsupported_media` برای فرمت یا کدک نامعتبر. |
| GET /{realm}/uploads/{id} | فقط همان بارگذار و scope مجاز ارسال → وضعیت آپلود | pending/ready؛ مهلت منقضی یا بارگذار دیگر رد می‌شود. پس از رفع مسدودی، بارگذاری `message` در گفتگوی واجد بازگشایی ممکن است. |
| POST /patient/conversations/{id}/initial-attachments | P+ مالک؛ `attachment_ids` مرتب، ۱ تا ۱۰ شناسه یکتای آماده همان گفتگو → فهرست پیوست‌ها | K برابر کلید ثبت موفق با outcome=created. اتصال دسته اتمیک است. هدایت به گفتگوی موجود مجوز اتصال پیوست اولیه نمی‌دهد. |
| GET /{realm}/conversations/{id}/attachments | مالک بیمار یا کارکنان با `conversation.read` → پیوست‌های اولیه متصل | فایل آماده و متصل‌نشده در فهرست یا دانلود قابل مشاهده نیست. |
| GET /staff/patients/{id}/attachments | S با `attachment.read` و scope → فهرست صفحه‌بندی فایل‌های متصل پرونده | Cursor به بیمار محدود است. |
| GET /{realm}/attachments/{id}/content | P مالک یا S با `conversation.read` → stream خصوصی فایل اصلی متصل به گفتگو | `?variant=playback` نسخه سازگار ویس را می‌دهد. هر دو نسخه Range، ممیزی مشاهده کارکنان و احراز مجدد دارند. نسخه در حال آماده‌سازی `503 voice_playback_pending` و `Retry-After` برمی‌گرداند. |
| GET، POST /staff/patients/{id}/notes | همه چهار نقش؛ POST با `text` و پاسخ `201 Note` با `version` | K برای POST؛ فهرست فقط کامنت‌های جاری. retry پس از ویرایش نسخه جاری و پس از حذف `404` برمی‌گرداند. |
| PATCH /staff/patients/{id}/notes/{note_id} | فقط سوپرادمین؛ `{text,version}` → `200 Note` با نسخه جدید | K,V. retry ویرایش موفق تا ۲۴ ساعت و تا وقتی نسخه نتیجه جاری است همان نتیجه را می‌دهد. بعد از ویرایش بعدی `409 stale_version` و بعد از حذف `404`. |
| DELETE /staff/patients/{id}/notes/{note_id} | فقط سوپرادمین؛ نسخه از `If-Match: "2"` → `204` | K,V. retry با همان کلید و نسخه تا ۲۴ ساعت `204` است. پس از حذف، درخواست با کلید تازه `404` است. |
| GET /staff/patients/{id}/timeline | S با مجوز هر بخش → داده Audit پالایش‌شده | block/unblock در سابقه نیست. ممیزی کامنت در PostgreSQL ثبت می‌شود و Timeline پرونده آن را برنمی‌گرداند. |

برای PATCH و DELETE کامنت، Origin و CSRF معتبر لازم‌اند. عدم تطابق نسخه جاری با نسخه درخواست تازه `409 stale_version` است. تغییر موفق و ممیزی همان تراکنش را دارند. رکورد OD-21 دقیقاً `operation` (`Edit` یا `Delete`)، `actor_id` و `occurred_at` دارد. متن کامنت در ممیزی یا رویداد دامنه ذخیره نمی‌شود.

`{realm}` فقط `patient` یا `staff` با policy مستقل همان ردیف است. فایل‌ها هرکدام حداکثر ۵۰ مگابایت و هر پیام حداکثر ۱۰ فایل دارند. واحد دقیق بایت در schema نمونه ۵۰٬۰۰۰٬۰۰۰ باشد و در طراحی CHAT-004 ثبت شود. سقف کلی فایل اضافه نمی‌شود. برای upload مستقیم، بدون اثبات hard limit در reverse proxy/object storage استفاده از آن به‌عنوان مسیر enforce شده مجاز نیست.

تا ۱۰ شناسه یکتای آپلود آماده با `purpose: "message"` در `attachment_ids` پیام پذیرفته می‌شوند. متن برای پیام دارای پیوست اختیاری است. شناسه‌ها باید به همان فرستنده و گفتگو تعلق داشته باشند و پیش‌تر مصرف نشده باشند. پیام، پیوست‌ها و رویداد در یک تراکنش ثبت می‌شوند. فایل آماده تا زمان اتصال قابل دانلود نیست. فهرست پیام فایل‌های متصل هر پیام را می‌دهد. فهرست فایل پرونده پیوست‌های اولیه و پیوست پیام‌ها را گردآوری می‌کند. در هدایت به گفتگوی فعال، پیش‌نویس فایل در حافظه کلاینت به مقصد منتقل می‌شود و آنجا دوباره مجوز آپلود می‌گیرد.

طبق OD-24، ویس با `audio/webm` (Opus) یا `audio/mp4` (AAC) آماده می‌شود. `duration_ms` برای ویس از اندازه‌گیری سرور به فراداده پیوست اضافه می‌شود. پیام و رویداد از قرارداد قبلی استفاده می‌کنند. Worker پس از اتصال به پیام، نسخه دیگر را برای سازگاری آماده می‌کند و فایل اصلی از همان URL پایه قابل دریافت است. سقف عمومی اندازه و تعداد پیوست در هر پیام برقرار است.

### ورودی ثبت مشاوره

ورودی متنی در CHAT-001 شامل `issue_type` با کدهای ثابت `tooth_pain`، `after_root_canal` و `other`، توضیح اختیاری `description` تا ۱۰۰۰ نویسه، `consent_version: "consultation-v1"`، `consent_locale: "fa" | "en"` و `consented: true` است. ایجاد و replay آن `201` و هدایت به گفتگوی موجود `200` دارد. نشست بیمار و CSRF معتبر لازم‌اند. ثبت موفق، نسخه و زبان رضایت و زمان را در PostgreSQL نگه می‌دارد. پیوست پس از ایجاد گفتگو از مسیر آپلود همان گفتگو و سپس `initial-attachments` متصل می‌شود.

در CHAT-004، URL انتقال نسبی و هم‌مبدأ است و به کاربر، گفتگو و مجوز ۱۵ دقیقه‌ای وابسته است. Backend حد اندازه و MIME واقعی را پیش از ثبت شیء در S3 خصوصی بررسی می‌کند. در retry، داده یکسان همان نتیجه را دارد. دانلود پروکسی احرازشده پس از هر درخواست، شامل Range، مجوز را دوباره بررسی می‌کند.

### ورودی انتخاب دندان در ثبت مشاوره

طبق OD-22، `tooth_selection` و `tooth_ids` هر دو اجباری‌اند. [JSON Schema](API_V1_SCHEMAS.json) این بخش از درخواست را با نام `ConsultationToothSelection` تعریف می‌کند.

| حالت | نمونه فیلدهای درخواست | قاعده |
|---|---|---|
| دندان مشخص | `{"tooth_selection":"selected","tooth_ids":[11,21]}` | دست‌کم یک کد صحیح عددی از بازه‌های ۱۱–۱۸، ۲۱–۲۸، ۳۱–۳۸ و ۴۱–۴۸. سرور مجموعه معتبر را مرتب و تکرارها را حذف می‌کند. |
| دندان نامشخص | `{"tooth_selection":"unknown","tooth_ids":[]}` | انتخاب صریح کاربر با آرایه خالی. این حالت در کلید گفتگو مستقل از مجموعه‌های دندان مشخص است. |

سرور باید فیلد غایب، حالت نامعتبر، کد دندان شیری یا خارج از فهرست، آرایه خالی در حالت `selected` و آرایه غیرخالی در حالت `unknown` را رد کند. داده انتخاب دندان فقط پس از OTP موفق و در API احرازشده مشاوره ارسال می‌شود. بدنه‌های draft، کپچا، ارسال OTP و تکمیل هویت داده انتخاب دندان ندارند. انتقال خصوصی فایل پس از OTP و اتصال به بیمار و گفتگو به تکمیل CHAT-001/004 وابسته است.

## REST — تقویم، نوبت و پرداخت

| روش و مسیر | دسترسی و ورودی → خروجی | retry، خطا یا اثر |
|---|---|---|
| GET /patient/visit-eligibilities | بیمار فعال → مجوزهای مراجعه خود و عنوان گفتگوی مربوط | بیمار مسدود یا حساب دیگر به امکان رزرو دسترسی ندارد. |
| GET /patient/visit-eligibilities/{id}/slots | P+ مالک eligibility؛ from/to → زمان‌های آزاد | قبل از نیازسنجی سمت سرور رد می‌شود. زمان دستگاه تصمیم‌گیر نیست. |
| GET /staff/calendar | پزشک، دستیار یا منشی؛ from/to → زمان و وضعیت درخواست در انتظار یا نوبت قطعی | from/to تاریخ میلادی تهران و انتها غیرشامل است. رابط نماهای روز/هفته/ماه/فهرست دارد. مشاوره و Hold پرداخت نمایش داده نمی‌شوند. |
| GET /staff/calendar/availability | همان سه نقش؛ doctor_id و from/to → بازه‌های آزاد خدمت مراجعه حضوری | بازه‌های فعلی طبق سیاست OD-05؛ پاسخ فقط زمان شروع و پایان است و منجر به ثبت ظرفیت نمی‌شود. |
| GET، PUT /staff/calendar/schedule | نشست کارمند با `calendar.manage` (سوپرادمین)؛ rules، exceptions، default_duration_minutes → تنظیم | K,V و CSRF در PUT. فاصله شروع، ظرفیت هر پزشک، افق و فهرست مدت‌ها مقادیر فقط‌خواندنی OD-05 هستند. |
| GET، POST /staff/settings/banks و PATCH، DELETE /staff/settings/banks/{id} | فقط سوپرادمین؛ `name` در فهرست مستقل مدیریت | K و CSRF در نوشتن. `version` در PATCH و DELETE. حذف آیتم را از فهرست فعال برمی‌دارد. نام بانک هرگز به بیمار یا درخواست وصل نمی‌شود. |
| POST /patient/booking-attempts | بیمار فعال و مالک؛ `eligibility_id`، `slot_id` (زمان شروع RFC 3339)، `has_booklet` → `id`، `version`، زمان، وضعیت دفترچه و مبلغ خلاصه | K و CSRF. مبلغ از سرور است. خلاصه ظرفیت را اشغال نمی‌کند. |
| POST /patient/booking-attempts/{id}/finalize | P+ مالک خلاصه ثبت‌شده → شناسه درخواست و وضعیت | K و CSRF. دفترچه‌دار با claim فوری در `pending_review` و آزاد در `payment_hold`. همان خلاصه نتیجه همان درخواست را برمی‌گرداند. |
| GET /patient/booking-attempts/{id} | بیمار مالک → خلاصه ثبت‌شده | خلاصه پیش از نهایی‌سازی ظرفیت اشغال نمی‌کند. |
| GET /patient/appointment-requests و GET /patient/appointment-requests/{id} | P مالک، شامل حساب مسدود → درخواست‌های رزرو؛ جزئیات با آخرین تلاش، نتیجه و مجوز retry | `appointment_request_id` و `payment_attempt_id` هر دو UUID داخلی‌اند. TrackId عمومی نمی‌شود. فیلد اختیاری `doctor` فقط نام نمایشی پزشک است. در صورت نبود مقدار، رابط عبارت «پزشک انتخاب‌شده» را نشان می‌دهد. |
| POST /patient/appointment-requests/{id}/payment-attempts | P+ مالک؛ `previous_payment_attempt_id` در تلاش مجدد → وضعیت و آخرین تلاش | K و CSRF. پیش‌نیاز معتبر، ظرفیت محفوظ و مهلت برقرار لازم‌اند. برای هر تلاش قبلی حداکثر یک تلاش جدید. پایان ظرفیت `410`. |
| GET /patient/payment-attempts/{id}/redirect | P+ مالک آخرین تلاش قابل‌هدایت → `303` به درگاه یا صفحه وضعیت | اولین خروج زمان ثبت‌شده را می‌سازد. درخواست‌های بعدی همان تاریخ را حفظ می‌کنند. Referrer فقط مبدأ سایت است. |
| GET /patient/payments/zibal/callback | TrackId زیبال → `303` به Requests، با جزئیات فقط برای بیمار دارای نشست معتبر | status، مبلغ و نتیجه از پارامتر بازگشت پذیرفته نمی‌شود. Verify از Backend و با مبلغ و سفارش ذخیره‌شده انجام می‌شود. |
| POST /patient/appointment-requests/{id}/cancel-payment | P مالک؛ `confirmed: true` → وضعیت لغو | K و CSRF. فقط Hold پرداخت لغو می‌شود. پرداخت دیررس پیگیری مالی همان تلاش را دارد. |
| GET /staff/appointment-requests | هر چهار نقش با `appointment.manage` → صف رزرو در انتظار، با `version` | مسیر مشترک دفترچه و پرداخت Verifyشده. گردش بعدی تابع مجوز مدیریت درخواست است. |
| GET /staff/patients/{id}/appointment-requests | S با `request.manage` → سوابق رزرو در پرونده | رزروهای دفترچه‌دار و Verifyشده، از جمله انقضای بدون پیگیری. پیوند گفتگو نیازمند مجوز جداگانه `conversation.read` است. |
| GET /{realm}/appointments و GET /{realm}/appointments/{id} | P مالک یا S دارای `appointment.manage` → نوبت، زمان، وضعیت و نسخه | پاسخ بیمار شامل نام نمایشی پزشک است. برای نوبت جایگزین، `no_show_appointment_id` مبدأ را مشخص می‌کند. در صورت انتقال بیعانه، `deposit_payment_attempt_id` و `deposit_transferred_at` شناسه داخلی پرداخت و زمان عملیات‌اند. |
| GET /{realm}/appointments/{id}/slots | P+ مالک یا S دارای `appointment.manage`؛ `from` و `to` → بازه‌های آزاد همان پزشک | بررسی مجدد ظرفیت در تراکنش نوشتن انجام می‌شود. |
| GET /{realm}/appointment-changes | P مالک یا S دارای `appointment.manage` → درخواست‌های تغییر زمان و لغو | زمان قبلی و پیشنهادی، وضعیت، نسخه و دلیل مصوب. نام ثبت‌کننده تصمیم در پاسخ کارکنان. |
| POST /patient/appointments/{id}/reschedule-requests | P+ مالک؛ `slot_id` به شکل RFC 3339 و `version` نوبت → درخواست در انتظار | K، CSRF و نسخه. قفل زمان جدید و آزادسازی فوری قبلی اتمیک است. |
| POST /patient/appointments/{id}/cancellation-requests | P+ مالک؛ `version` نوبت → درخواست لغو در انتظار | K و CSRF. لغو قطعی و آزادسازی تابع تصمیم کارکنان است. |
| POST /staff/appointment-requests/{id}/decisions | S با `appointment.manage`؛ `AppointmentDecision` → نتیجه رزرو | K و CSRF. تأیید بدون دلیل و رد رزرو با یکی از سه دلیل مصوب. `time_full` نیازمند `slot_id` جایگزین است. |
| POST /staff/appointments/{id}/actions | S با `appointment.manage`؛ `AppointmentAction` → نتیجه اقدام | K، CSRF و نسخه. زمان جایگزین یا لغو با دلیل مصوب، ظرفیت و عودت مشمول در یک تراکنش ثبت می‌شوند. `no_show` برای نوبت قطعی پس از رسیدن زمان مراجعه، همان نوبت را در سابقه حفظ و یک پیگیری یکتا ایجاد می‌کند. |
| POST /staff/appointment-changes/{id}/decisions | S با `appointment.manage`؛ `version` درخواست و `action` با مقدار `approve` یا `reject` → نتیجه | K و CSRF. اگر در رد تغییر ساعت قبلی پر باشد، `needs_alternative` ثبت می‌شود. |
| GET /staff/appointment-availability | S با `appointment.manage`؛ پزشک و بازه → زمان‌های آزاد Requests | مجوز مستقل از تنظیم تقویم و نقش منتسب گفتگو است. |
| GET /staff/appointment-doctors و POST /staff/patients/{id}/manual-appointments | S با `request.manage`؛ پزشکان فعال؛ برای ثبت، `doctor_id` و `slot_id` | K و CSRF در ثبت. نوبت دستی از همان قید ظرفیت، بدون درگاه، با منبع و اقدام‌کننده ثبت می‌شود. |
| POST /{realm}/appointment-replacements/{id}/selection | P+ مالک مورد جایگزین یا S دارای `appointment.manage`؛ `slot_id` و `version` مورد → نتیجه | K و CSRF. کارمند جایگزین را قطعی می‌کند. بیمار درخواست بررسی تازه با زمان محفوظ ثبت می‌کند. |
| GET /{realm}/no-show-followups و GET /{realm}/no-show-followups/{id}/slots | P مالک یا S با `appointment.manage` → پیگیری‌های Requests و بازه‌های آزاد قابل انتخاب | فهرست با `before` و `pending`، شامل وضعیت، مجوز اقدام و اطلاعات جایگزین یا عودت است. برای حساب فعال، بیمار می‌تواند پیگیری دارای بیعانه واجد شرایط یا مورد واگذارشده توسط کارکنان را انتخاب کند. |
| POST /patient/no-show-followups/{id}/selection و POST /staff/no-show-followups/{id}/decisions | P+ مالک؛ `version` و `slot_id`. S با `appointment.manage`؛ `version` و `action` با مقدار `reschedule`، `offer_reschedule` یا `refund` → نتیجه پیگیری | K و CSRF. انتخاب زمان جایگزین، با `slot_id` به شکل RFC 3339، نوبت را مستقیم قطعی می‌کند. رزرو ظرفیت، انتقال یک‌باره بیعانه Verifyشده و ثبت ممیزی اتمیک‌اند. ظرفیت پر پاسخ `409` می‌دهد و انتخاب دوباره ممکن است. ارجاع به عودت همان مسیر دستی را فعال می‌کند. |
| GET /staff/settings/payment-gateways/{provider} | فقط Superadmin با `payment.settings.manage` → فراداده ثبت، `sandbox_status`، `production_status` و `last_sandbox_verified_at` در صورت وجود Verify موفق | نام ارائه‌دهنده MVP برابر `zibal`. وضعیت هر محیط به اعتبار کلید ذخیره‌شده وابسته است. Sandbox برای Callback نامعتبر وضعیت مستقل دارد. زمان Verify از شواهد پرداخت Sandbox می‌آید. پاسخ بدون Merchant و با `Cache-Control: no-store`. |
| PUT /staff/settings/payment-gateways/{provider} | فقط Superadmin، `version` و دست‌کم یک فیلد از `enabled`، `sandbox_merchant` و `production_merchant` → همان پاسخ فراداده GET | K و CSRF. فیلد Merchant فقط‌نوشتنی است. فیلد حذف‌شده از بدنه مقدار قبلی را حفظ می‌کند. رشته خالی آن Merchant را پاک می‌کند. نسخه قدیمی 409 و کلید در دسترس نبودن 503. محیط فعال Sandbox و Endpoint ثابت هستند. |
| GET /staff/payment-reviews | S با `appointment.manage`؛ `before` اختیاری → تلاش‌های مبهم و پرداخت‌های نیازمند عودت | شناسه درگاه و مرجع بانک فقط در پنل کارکنان مجاز، صفحه‌بندی با `next_before`. `sandbox_verified` تأیید آزمایشی را مشخص می‌کند و مرجع بانک می‌تواند در Sandbox خالی باشد. |
| GET /patient/appointment-requests/{id} | P مالک → در صورت عودت، وضعیت قابل مشاهده در `refund_status` | مرجع بانک، شناسه بیرونی یا یادداشت عملیات داخلی در پاسخ بیمار قرار نمی‌گیرد. |
| POST /staff/refund-requests/{id}/approve | S با `appointment.manage` → `approved_awaiting_manual_record` | K و CSRF. رقابت با قفل ردیف حل می‌شود. |
| POST /staff/refund-requests/{id}/manual-completion | S با `appointment.manage`؛ `date` میلادی، `time` به وقت تهران و `comment` اختیاری → `completed` | K و CSRF. مبلغ در تلاش پرداخت ذخیره شده است. عملیات انتقال وجه خارج از سامانه انجام می‌شود. |
| POST /staff/refund-requests/{id}/decisions | S با `appointment.manage`؛ `version`، `reason` و هنگام انتخاب جایگزین `slot_id` → تصمیم | K و CSRF. دلایل `patient_will_attend` و `late_cancellation`. در مسدودی یا اشغال وقت، وضعیت `waiting_unblock` یا `needs_alternative` ثبت می‌شود. |
| GET /{realm}/refund-requests/{id}/slots | P+ مالک یا S با `appointment.manage`؛ بازه تهران → زمان آزاد نوبت مشمول جایگزینی | فقط در `needs_alternative` و با حساب فعال. |
| POST /patient/refund-requests/{id}/replacement | P+ مالک؛ `version` و `slot_id` → `replacement_pending` | K و CSRF. ظرفیت برای بررسی حفظ می‌شود و تصمیم را کارمند در Requests ثبت می‌کند. |

### تنظیم برنامه کاری در APT-001

در PUT، بدنه شامل `version` فعلی، `default_duration_minutes` (پیش‌فرض ۶۰، یکی از ۳۰، ۴۵، ۶۰، ۹۰ یا ۱۲۰ دقیقه)، `rules` و `exceptions` است. هر قاعده هفتگی `weekday` (۰ یکشنبه تا ۶ شنبه) و آرایه غیرخالی `windows` دارد. روز بدون قاعده تعطیل است. هر استثنا `date` میلادی در قالب `YYYY-MM-DD` و `windows` دارد. استثنا ساعات هفتگی همان روز تهران را جایگزین می‌کند و آرایه خالی روز را می‌بندد.

هر بازه با `start` و `end` در قالب `HH:MM` به وقت تهران تعریف می‌شود. `24:00` برای انتهای روز پذیرفته می‌شود. بازه‌ها نیمه‌باز و بدون هم‌پوشانی هستند. فاصله میان آن‌ها زمان استراحت است. پاسخ GET و PUT این فیلدها را همراه `time_zone: "Asia/Tehran"` ، `slot_interval_minutes: 30`، `capacity_per_doctor: 1`، `booking_horizon_days: 30`، `allowed_duration_minutes: [30,45,60,90,120]` و در صورت ثبت تغییر `updated_at` برمی‌گرداند. GET برای آخرین نسخه‌ای با مدت قدیمی خارج از فهرست، پیش‌فرض عملیاتی ۶۰ را نشان می‌دهد و نسخه و مقدار تاریخی را در پایگاه حفظ می‌کند. PUT موفق یک نسخه قابل ممیزی با شناسه و نقش کارمند و زمان در PostgreSQL ثبت می‌کند. replay معتبر همان نسخه ثبت‌شده را برمی‌گرداند، حتی اگر برنامه بعداً تغییر کند. دو تغییر با نسخه یکسان فقط یک ثبت جدید خواهند داشت.

### Slot و کنترل ظرفیت در APT-002

شروع‌ها روی دقیقهٔ ۰۰ و ۳۰ ساعت محلی تهران قرار می‌گیرند. کل مدت از تنظیم خدمت `clinic_service_durations` و در نبود آن از مدت پیش‌فرض مرکز به‌دست می‌آید و در ساعات کاری پیوسته جا می‌شود. بازه‌ها نیمه‌بازند. شروع باید پس از اکنون و پیش از همان ساعت محلی در ۳۰ روز تقویمی آینده باشد. تعطیلی یا استثنای تاریخ بر قاعده هفتگی مقدم است. قید PostgreSQL بازه‌های فعال هم‌پوشان برای همان پزشک را رد می‌کند. OD-27 از ساعت PostgreSQL برای سقف ۱۵ دقیقه ظرفیت و نخستین هدایت درگاه استفاده می‌کند. مهلت هر Redirect زودترین پایان بازه ۱۰ دقیقه‌ای و سقف درخواست است. ظرفیت با گذر زمان یا لغو تأییدشده آزاد می‌شود و پیگیری TrackId متعلق به همان تلاش ادامه دارد.

## REST — اعلان و تحلیل

| روش و مسیر | دسترسی و ورودی → خروجی | retry، خطا یا اثر |
|---|---|---|
| GET /{realm}/notifications | actor مورد اعلان → لیست و مقصد نسبی مجاز | پس از تغییر مجوز، مقصد در پاسخ و هنگام بازکردن مجدداً مجازسنجی می‌شود. اعلان مرورگر متن حساس ندارد. |
| PUT /{realm}/notifications/{id}/read | actor گیرنده → read_at | idempotent؛ فقط اعلان، cursor چت مستقل. |
| POST /public/acquisition/touches | نسخه بعدی طبق OD-16. A پس از رضایت مصوب؛ source/medium/campaign/referrer hostname/landing path پاک‌سازی‌شده → 202 | K؛ شناسه بازدید تصادفی first/last touch داخلی. اتصال داخلی به patient کنترل شده و ابزار بیرونی داده مستقیم یا پزشکی دریافت نمی‌کند. فعال‌سازی OD-16/19. |
| GET /staff/analytics/acquisition | نسخه بعدی طبق OD-16. S با مجوز گزارش؛ بازه محدود → آمار تجمیعی کانال‌ها | هیچ ردیف بیمار، شناسه مستعار پایدار بیرونی یا URL کامل حساس برنمی‌گردد. |

NOTIF-001 در `/staff/notifications` حداکثر ۵۰ مورد تازه‌تر گیرنده را در `items` برمی‌گرداند. اعلان گفتگو با `conversation_id` و اعلان درخواست با `request_id` و `request_type` مشخص می‌شود. PUT خواندن به نشست، مجوز جاری، گیرنده و CSRF معتبر محدود است و همان `read_at` را در هر تکرار برمی‌گرداند. اعلان‌های درخواست به تب Requests می‌روند. مقصدِ خارج‌شده از صف فعال با `GET /staff/appointment-notice-targets/{id}?type=...` و کنترل `appointment.manage` خوانده می‌شود.

### قرارداد داخلی پیامک بیمار (OD-30)

- درخواست‌های OTP موجود همان پاسخ‌ها، محدودیت‌ها و جریان تأیید را دارند. API به‌صورت هم‌زمان از `verify/lookup` با قالب OTP استفاده می‌کند. Worker قالب‌های فارسی و انگلیسی رویداد را از زبان پروفایل بیمار انتخاب و با `sms/send` ارسال می‌کند. هر دو مسیر آداپتور Kavenegar مشترک دارند.
- پیامک ثبت رزرو دفترچه‌دار هنگام ورود به صف بررسی و برای بیمار آزاد فقط پس از Verify و تخصیص موفق ظرفیت در همان تراکنش صف ثبت می‌شود. ثبت، تأیید، رد، تغییر و لغو قالب متناسب با نتیجه ثبت‌شده دارند. یادآوری نوبت قطعی به‌ازای همان نوبت و زمان مراجعه، در موعد `starts_at − 24h` ایجاد می‌شود. نوبت لغوشده یا زمان تغییریافته در موعد قبلی یادآوری نمی‌گیرد. اگر هنگام تأیید کمتر از ۲۴ ساعت مانده باشد، پیامک تأیید ارسال می‌شود.
- `PUT /patient/conversations/{id}/read` و فرمان هم‌ارز `conversation.read` در WebSocket از نشانگر مشترک حساب استفاده می‌کنند. رسیدن نشانگر خواندن به آخرین پیام کارکنان دوره را می‌بندد. Worker زیر قفل همان بیمار وضعیت گفتگو را دوباره می‌خواند. موعد اول `20m` پس از شروع دوره و موعد دوم `60m` پس از زمان پذیرش اولین ارسال نزد Kavenegar است. زمان‌بندی و سقف دو پیامک به‌ازای دوره در PostgreSQL نگهداری می‌شود.
- پیامک رویدادی به تعداد محدود با همان `localid` تلاش مجدد می‌شود. بازیابی یک پاسخ مبهم از رکورد اولیه کاوه‌نگار زمان ارسال اول را حفظ می‌کند. پذیرش توسط Kavenegar به معنی تحویل به گوشی نیست. Payloadهای REST و WebSocket و گیرنده‌های داخل پنل و Browser طبق قرارداد موجود ادامه دارند. صف داخلی شناسه و زمان‌های لازم را نگه می‌دارد و پیامک از قالب ثابت بدون محتوای چت یا اطلاعات پزشکی ساخته می‌شود. [مستند REST کاوه‌نگار](https://kavenegar.com/rest.html)

مسائل حل‌نشده اعلان، دفترچه، دسترسی و رسانه در [رجیستر](OPEN_DECISIONS_FA.md) ثبت شده‌اند. بررسی حقوقی متن و مدت نگهداری در OD-19 وضعیت Deferred دارد.

## WebSocket و بازیابی

`GET /api/v1/{realm}/ws` فقط پس از احراز نشست/Origin، انتقال امن و rate limit. client `subscribe` با نوع topic allowlist و resource شناسه معتبر می‌دهد. سرور membership و مجوز scope را برای هر subscribe، command و قبل از تحویل مجدد کنترل می‌کند. انقضای نشست موجب قطع اتصال می‌شود؛ سابقه خواندنی مالک مسدود در scope خودش باقی می‌ماند. ping/pong در سطح transport و reconnect با backoff/jitter. cursor پایدار در realm/actor، منابع و مجوز فعلی محدود است.

فرمان `message.send` همان MessageInput و idempotency REST را دارد و ack با MessageOutcome می‌دهد. `conversation.read` همان `through_seq` معتبر REST و ack مقدار نهایی دارد. ack دارای `command_id` است و خطا کد عمومی دارد. افت ack با همان `client_message_id` قابل retry است. سقف متن ۳۰۰۰ نویسه است. گزارش فهرست صعودی با `after_seq` و گزارش صفحه‌های قدیمی‌تر با `before_seq` بازیابی می‌شود. توضیحات اولیه مشاوره در نمای گفتگو و cursor شماره ۱ باقی می‌ماند.

موضوع‌های فعال `conversation` با شناسه گفتگو، `inbox` و `requests` هستند. subscribe اولیه، watermark و cursor مقید به نقش دسترسی، حساب و موضوع می‌دهد. کلاینت بعد از ack نمای REST را می‌خواند. در اتصال مجدد همان cursor را به subscribe می‌دهد و سرور رویدادهای باقی‌مانده را مرتب از PostgreSQL ارسال می‌کند. مسیر `GET /api/v1/{realm}/sync?topic=...&resource_id=...&cursor=...` نیز برای همین replay مجاز در دسترس است. cursor متعلق به حساب یا موضوع دیگر رد می‌شود. cursor جلوتر از watermark با `410 cursor_expired` باعث خواندن نمای REST و subscribe تازه می‌شود. رویدادها پس از Commit از PostgreSQL به همه نمونه‌های API می‌رسند. پیاده‌سازی فعلی برای دریافت رویداد PostgreSQL را دوره‌ای بررسی می‌کند. Redis برای محدودیت بازکردن اتصال استفاده می‌شود.

جریان `requests` تغییر وضعیت `appointment_request.changed` را به بیمار مالک و کارکنان دارای `appointment.manage` می‌فرستد. Outbox از `patient_id` برای مسیریابی داخلی استفاده می‌کند و در خروجی فقط `request_id`، `status` و در صورت وجود `version` و `request_type` می‌آیند. `request_type` فقط برای ثبت تازه `booking`، `reschedule` یا `cancel` تولید می‌شود و مبنای اعلان کارکنان است.

| رویداد | داده محدود | مخاطب و اثر |
|---|---|---|
| conversation.created | conversation_id، version | بیمار مالک و Sهای واجد دسترسی به موضوع؛ تحویل اعلان برای پزشک/دستیار/منشی طبق تصمیم مالک. |
| conversation.reopened | conversation_id، version | همان گفتگوی قدیمی و یک اعلان در بازگشایی واقعی. redirect فقط جواب فرمان است. |
| conversation.changed | conversation_id، version | اعضای مجاز، برای رندر تازه status و eligibility؛ محتوای فایل در event نیست. |
| message.created | conversation_id، message_id، seq | اعضای مجاز؛ محتوای کامل از REST. اعلان Browser جداگانه برای هر پیام عادی ساخته نمی‌شود. |
| conversation.assignment.changed | conversation_id | فقط کارکنان دارای مجوز خواندن چت؛ تازه‌سازی مسئول در نمای REST. |
| conversation.read.changed | conversation_id، through_seq، unread_conversations | فقط actor خواننده. به‌روزرسانی شمارنده سایر کارکنان به خواندن او وابسته نیست. |
| appointment_request.changed | request_id، status، version و request_type در صورت وجود | بیمار مالک و کارکنان مجاز. نوع جدید درخواست یک اعلان برای پزشک و مدیران مجاز دارد، وضعیت نهایی به همه پنل‌های مجاز همگام می‌شود. |
| appointment.changed | appointment_id، version، status | بیمار مالک و Sهای مجاز تقویم/درخواست. |
| refund_request.changed | refund_request_id، version، status | فقط بیمار مالک و کارکنان مجاز؛ دلیل مجاز از REST، کامنت خصوصی در event نیست. |
| notification.created | notification_id | فقط گیرنده؛ مقصد از نمای مجاز. Browser به اجازه کارمند وابسته و اعلان داخل پنل مستقل است. |

envelope نوع‌وابسته `{event_id,type,occurred_at,cursor,data}` است. WS کلید Merchant، OTP، متن پیام/کامنت، Mobile، metadata پزشکی و لینک امضاشده را broadcast نمی‌کند. Browser Notification محتوا را عمومی نگه می‌دارد و پیوند به مقصد هنگام بازشدن دوباره reauthorize می‌شود. گیرنده تعریف‌شده اعلان چت به‌تنهایی مجوز مشاهده محتوای پزشکی کسب نمی‌کند. `GET /{realm}/sync` فقط eventهایی را می‌دهد که actor در زمان تحویل بتواند resource را ببیند.

## سناریوهای بازبینی منفی و retry

| سناریو | انتظار قرارداد |
|---|---|
| OTP لندینگ بدون کپچا، توکن نامعتبر و challenge عادی به‌جای لندینگ | رد سمت Backend؛ OTP قبلی یا مسیر عادی مجوز draft محسوب نمی‌شود. |
| حساب موجود با نام دیگر از لندینگ، retry نهایی | نام موجود حفظ و نتیجه created/redirected پایدار؛ بدون درخواست نوبت. |
| دندان هم‌کلید، ایجاد هم‌زمان یا ارسال به بسته پس از رفع | created/reopened/redirected قابل تفکیک و قدیمی فقط در بازگشایی واقعی فعال می‌شود. |
| دو کارمند، ack از دست رفته، cursor stale یا reconnect | اثر پیام/تصمیم تکرار نمی‌شود؛ خواندن فقط actor را تغییر می‌دهد؛ reload REST در 410. |
| نشست کارکنان برای API بیمار، شناسه بیمار دیگر، اتصال باز با حساب مسدود | realm غلط 401، scope نامجاز 404 و mutation ممنوع 403؛ سوابق مجاز خواندنی. |
| کارمند بدون capability، URL فایل شخص دیگر و کامنت از endpoint بیمار | پاسخ فاقد داده حساس. پیوست قبل از ready قابل انتشار نیست. |
| فایل بیش از سقف یا ۱۱ فایل | upload 413 و پیام نامعتبر رد می‌شود. MIME غیرمجاز 415. |
| Slot بدون eligibility، رقابت ظرفیت و stale decision | 403/409 از Backend؛ شرط UI به‌تنهایی کافی نیست. |
| Callback تکراری، مبلغ نابرابر، timeout و Verify بعد از آزادسازی | اثر مالی و ساخت Request وابسته به Verify و تراکنش است؛ pending و تطبیق حفظ می‌شوند. |
| رد عودت و Slot پر یا حساب مسدود؛ دوبار ثبت نتیجه | 409 در شاخه وابسته؛ مبلغ از سفارش و ثبت دوباره بدون اثر. |
| payload تحلیل یا event شامل PII یا متن | validator و projection باید رد کنند و در لاگ عمومی ذخیره نکنند. |
