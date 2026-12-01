# تصمیم‌های معماری فاز ۱

## ADR-17 — npm workspaces و واحدهای build

وضعیت **Accepted** در دامنه INF-001. Node.js 24 LTS و npm 11 با نسخه 24.23.0/11.21.3 برای توسعه و CI. یک lockfile در ریشه، `npm ci` و سه workspace `@bita/site`، `@bita/staff` و `@bita/ui`. npm همراه Node ابزار نصب شده و lockfile واحد و وابستگی محلی UI را مدیریت می‌کند. هر Next app خروجی standalone مستقل دارد و tracing را از ریشه workspace اجرا می‌کند. Go ماژول مستقل `apps/api` است و کد واقعی API و Worker زیر همان ماژول افزوده می‌شوند. [دوره پشتیبانی Node.js](https://nodejs.org/en/about/previous-releases) · [Next.js Output File Tracing](https://nextjs.org/docs/app/api-reference/config/next-config-js/output)

## ADR-18 — Go transport و دو process

وضعیت **Accepted** برای اسکلت فاز ۱. از Chi v5 برای مسیرهای HTTP و گروه نسخه /api/v1 استفاده می‌شود. Config و health در internal و ورودی‌های API و Worker در cmd مستقل‌اند. هر دو از runtime مشترک، لاگ JSON و graceful shutdown مشترک استفاده می‌کنند. readiness راه اتصال بررسی زیرساخت را فراهم می‌کند. [مخزن Chi](https://github.com/go-chi/chi)

## ADR-19 — مسیر دو زبانه و پوسته پنل

وضعیت **Accepted** برای اسکلت فاز ۱. مسیرهای /fa و /en جهت سند را تعیین می‌کنند. انتخاب زبان در cookie میزبان ذخیره می‌شود و ریشه به زبان انتخابی هدایت می‌کند. مسیر محلی بیمار در /portal است و انتخاب مسیر/زیردامنه نهایی طبق OD-01 باقی است. ورود کارکنان و داده‌های پنل در فازهای وابسته اجرا می‌شوند. فونت فارسی در build بسته‌بندی می‌شود.
