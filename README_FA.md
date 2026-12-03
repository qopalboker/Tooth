# بسته اجرای BITA ENDODONTICS

این مخزن شامل مستندات اجرایی پروژه است. وضعیت و ترتیب کار در [Roadmap اجرایی](docs/ROADMAP_FA.md) ثبت می‌شوند.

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
