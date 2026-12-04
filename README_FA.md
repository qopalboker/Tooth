# بسته اجرای BITA ENDODONTICS

این مخزن شامل مستندات اجرایی پروژه است. وضعیت و ترتیب کار در [Roadmap اجرایی](docs/ROADMAP_FA.md) ثبت می‌شوند.

## راه‌اندازی محلی با Docker

از ریشه مخزن اجرا کنید. Docker Engine و Docker Compose v2 لازم‌اند و اولین Build برای دریافت تصاویر و وابستگی‌ها به اینترنت نیاز دارد.

```bash
docker compose up -d --build
docker compose ps
docker compose ps -a bootstrap
```

سایت و پنل بیمار در `http://bita.localhost:8080/fa/portal/login` و ورود کارکنان در `http://panel.bita.localhost:8080/fa/login` هستند. بخش **Development Access** در هر صفحه، اطلاعات حساب‌های همان پنل را نشان می‌دهد. استک توسعه با داده ساختگی و بدون حساب سرویس بیرونی راه می‌افتد. [تنظیمات توسعه](.env.example)

| نقش | نام کاربری یا موبایل | رمز اولیه یا OTP |
| --- | --- | --- |
| بیمار | `09000000000` | `123456` |
| پزشک | `demo-doctor` | `bita-demo-doctor` |
| دستیار | `demo-assistant` | `bita-demo-assistant` |
| منشی | `demo-secretary` | `bita-demo-secretary` |
| سوپرادمین | `admin` | `123456789`، با تغییر اجباری در نخستین ورود |

شماره ساختگی را در صفحه ورود بیمار وارد کنید، کد را درخواست کنید و OTP نمایش‌داده‌شده را در فرم وارد کنید. برای جریان مشاوره، فرم را با همان شماره تکمیل و تأیید کنید، **Development/Test CAPTCHA** را حل کنید و سپس OTP را درخواست و تأیید کنید. ارائه‌دهنده Mock SMS فقط برای حساب بیمار Seed شده کار می‌کند. در فاصله ۳۰ ثانیه‌ای میان دو درخواست باید صبر کنید.

Compose توسعه هر Mock را با پرچم مستقل فعال می‌کند. `BITA_ENABLE_MOCK_SMS=false` و `BITA_ENABLE_MOCK_CAPTCHA=false` آن‌ها را خاموش می‌کنند. `BITA_TEST_OTP` فقط کد شش‌رقمی Mock را تغییر می‌دهد. گردش ورود عادی، انقضای دو دقیقه‌ای و محدودیت ارسال و تلاش برقرارند. اجرای مجدد `docker compose up -d --build` داده‌ها، نام کاربری و رمز تغییرکرده را حفظ می‌کند. [راهنمای Compose و Codespaces](docs/DEVELOPMENT_COMPOSE_FA.md)

پس از شروع، وضعیت Nginx تا اولین Health Check ممکن است `starting` باشد. `docker compose ps` سلامت هشت سرویس و `docker compose ps -a bootstrap` نتیجهٔ Job مهاجرت را نشان می‌دهد.

| عملیات | فرمان |
|---|---|
| توقف | `docker compose stop` |
| شروع دوباره بعد از توقف | `docker compose up -d` |
| Restart سرویس‌های برنامه | `docker compose restart api worker site staff nginx` |
| لاگ‌ها | `docker compose logs -f --tail=100` |
| نتیجه مهاجرت | `docker compose ps -a bootstrap` و `docker compose logs bootstrap` |
| حذف کانتینرها و شبکه با حفظ Volumeها | `docker compose down` |

برای بکاپ محلی، یک مسیر تازه خارج از مخزن و در فضای رمزنگاری‌شده در `BITA_BACKUP_DIR` تعیین کنید. فرمان‌ها ورودی و پردازش نوشتن را در طول بکاپ متوقف می‌کنند.

```bash
umask 077
mkdir -p "${BITA_BACKUP_DIR:?Set the backup directory outside the repository}"
docker compose stop nginx api worker minio
docker compose exec -T postgres pg_dump -Fc -U bita_dev -d bita_dev > "$BITA_BACKUP_DIR/postgres.dump"
docker compose run --rm --no-deps -T --entrypoint tar minio -C /data -czf - . > "$BITA_BACKUP_DIR/minio-data.tar.gz"
docker compose run --rm --no-deps -T --entrypoint tar api -C /var/lib/bita/keys -czf - . > "$BITA_BACKUP_DIR/local-keys.tar.gz"
```

این آرشیو MinIO به نسخه و پیکربندی ذخیره‌ساز محلی وابسته است. برای جابه‌جایی به Storage دیگر از بکاپ سطح اشیای S3 استفاده کنید. اگر کلیدها از Secret محیط تزریق شده‌اند، نسخهٔ حفاظت‌شدهٔ همان کلیدها برای بازیابی لازم است. پس از تکمیل بکاپ `docker compose up -d` را اجرا کنید. [راهنمای بکاپ و بازیابی](docs/BACKUP_RESTORE_FA.md)

## تنظیم ArCaptcha

در تنظیمات پنل Superadmin، کلید سایت و کلید محرمانهٔ صادرشده برای میزبان عمومی را ثبت کنید. فرم مشاوره در صفحهٔ تازه از Site Key جاری استفاده می‌کند. کلید محرمانه فقط هنگام ثبت یا تعویض وارد می‌شود و در پنل به نمایش درنمی‌آید.

برای بررسی اتصال، «باز کردن چالش آزمایشی» را بزنید و چالش را روی میزبان عمومی حل کنید. توکن یک‌بارمصرف را در پنل وارد کنید و «بررسی اتصال» را بزنید. نتیجه از Verify سمت سرور ثبت می‌شود و این آزمون، مشاوره یا پیامک ایجاد نمی‌کند. برای Verify واقعی، API به دسترسی خروجی HTTPS به ArCaptcha و کلید دامنه نیاز دارد. [راهنمای Verify ارائه‌دهنده](https://github.com/arcaptcha/arcaptcha-docs/blob/main/versioned_docs/version-4.0.0/installation.md)

## تنظیم زیبال

در تنظیمات درگاه پنل Superadmin، Merchant محیط موردنظر را وارد کنید. Sandbox از مقدار رسمی `zibal` و Callback HTTPS محیط آزمایشی استفاده می‌کند. پنل اعتبار پیکربندی و زمان آخرین Verify موفق را نشان می‌دهد. فعال‌سازی پرداخت Production به تأیید مستقل مالک نیاز دارد. [روش بازآزمایی Sandbox](apps/api/README.md#zibal-sandbox)

## دامنه و HTTPS

دامنهٔ انتشار `bitaendo.ir` و میزبان کارکنان `panel.bitaendo.ir` است. تنظیم محلی از `bita.localhost` استفاده می‌کند. `BITA_PUBLIC_DOMAIN` میزبان Nginx، مبدأ هر دو پنل، URL عمومی سایت و Callback زیبال را تعیین می‌کند. تنظیمات انتشار و روش آزمون روی میزبان منتخب در راهنمای استقرار آمده‌اند. [نمونه محیط انتشار](.env.production.example) · [راهنمای دامنه و TLS](docs/RELEASE_PHASE_06_FA.md#دامنه-و-tls)

| سند | کاربرد |
|---|---|
| [AGENTS.md](AGENTS.md) | قواعد پروژه و ترتیب اعتبار منابع |
| [مرجع رسمی ۱.۲](reference/PRODUCT_REFERENCE_v1.2.md) | استخراج مرجع Word رسمی، محفوظ تا اجازه جداگانه انتشار |
| [مکمل جاری ۱.۲](docs/BITA_PRODUCT_OWNER_DECISIONS_SUPPLEMENT_v1.2.md) | رفتارهای تکمیلی و جایگزین مصوب |
| [رجیستر تصمیم‌ها](docs/OPEN_DECISIONS_FA.md) | تصمیم نهایی بازگشایی/هدایت، نقاط باز و تغییرات در انتظار نسخه بعدی مرجع |
| [Backlog](docs/backlog.yaml) و [کارت‌ها](docs/tasks/) | قرارداد دامنه، پذیرش و وابستگی ۴۵ شناسه |
| [معماری](docs/ARCHITECTURE_FA.md) و [پذیرش](docs/ACCEPTANCE_FA.md) | قراردادهای مشترک و معیارهای پذیرش |
| [راهنمای Codex](docs/CODEX_WORKFLOW_FA.md) و [گردش کار](docs/WORKFLOW_FA.md) | Preflight، اجرای فازها و تأیید انسانی |

[مکمل ۱.۱](docs/BITA_PRODUCT_OWNER_DECISIONS_SUPPLEMENT_v1.1.md) برای تاریخچه نگهداری می‌شود. فایل [V6](reference/homepage-v6-visual-reference.html) مرجع بصری است.

## شروع با Codex

1. در ریشه همین مخزن، [تنظیم پروژه](.codex/config.toml)، AGENTS و کنترل‌های مؤثر نشست را بررسی کنید.
2. [Prompt 00](prompts/codex/00-repository-audit.md) را برای ممیزی خواندنی اجرا کنید. نتیجه آن ورودی SET-001 است.
3. مالک، شروع فاز اجرایی ۰ را جداگانه تأیید کند. [Prompt 01](prompts/codex/01-phase-start.md) برای Preflight و [Prompt 02](prompts/codex/02-phase-execute.md) پس از اجازه اجرا استفاده می‌شوند. Backlog → Ready در Preflight ثبت‌شدنی است. وضعیت جاری در Roadmap است و WEB-003 خارج از دامنه است.
4. برای Codex هر فاز یک شاخه و هر تسک یک commit محلی دارد. شاخه bootstrap محل آماده‌سازی است. بعد از گزارش و تأیید [Phase Gate](harness/phase-gates/README.md)، شروع فاز بعد مجوز جداگانه می‌خواهد.
5. QA و Restore در محیط اجرای موجود انجام می‌شوند. بررسی نهایی و UAT روی سرور منتخب مالک و Go-live پس از اجازه صریح انجام می‌شوند. [راهنمای انتشار](docs/RELEASE_PHASE_06_FA.md)

## Workspace توسعه

با Node.js 24.23.0 و npm 11.21.3 از ریشه مخزن اجرا کنید.

```bash
npm ci
npm run lint
npm run typecheck
npm run build
```

برای build هر اپ از `npm run build --workspace @bita/site` یا `npm run build --workspace @bita/staff` استفاده کنید. UI مشترک در `packages/ui` و ماژول Backend در `apps/api` قرار دارد. [ADR فاز ۱](docs/ADR_PHASE_01_FA.md)

محیط کامل توسعه با Docker Compose و داده ساختگی در [راهنمای Compose](docs/DEVELOPMENT_COMPOSE_FA.md) آمده است.


## ساخت اولین سوپرادمین Production

این فرمان عملیاتی را پس از migration، در محیط مجاز Production با فایل تنظیمات انتشار اجرا کنید. یک رمز موقت تصادفی ۲۴ تا ۲۵۶ بایتی از Secret Manager تهیه کنید. فرمان رمز را از stdin دریافت می‌کند و PostgreSQL ایجاد هم‌زمان یا تکراری حساب اولیه را رد می‌کند. پس از ورود از میزبان `panel`، رمز تازه باید پیش از باز شدن پنل ثبت شود.

```bash
read -rs -p 'Temporary superadmin password: ' bita_initial_password
printf '\n'
printf '%s\n' "$bita_initial_password" | docker compose --env-file .env.production \
  -f compose.yaml -f compose.production.yaml run --rm --no-deps -T bootstrap \
  /app/bita-db production-staff-bootstrap clinic-admin
unset bita_initial_password
```

برای نام کاربری دلخواه، `clinic-admin` را جایگزین کنید. Build انتشار Seed توسعه و Mockها را ندارد. API، Worker و Job مهاجرت تنظیمات Mock را در Production رد می‌کنند. API و Worker با دیتابیس حاوی حساب‌های Seed توسعه شروع نمی‌شوند. [نمونه تنظیمات انتشار](.env.production.example)
