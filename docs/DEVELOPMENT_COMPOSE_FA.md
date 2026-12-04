# محیط Docker توسعه

از ریشه مخزن اجرا کنید.

```bash
docker compose up -d --build
docker compose ps
docker compose ps -a bootstrap
```

- سایت و اسکلت پنل بیمار در `http://bita.localhost:8080` و پنل کارکنان در `http://panel.bita.localhost:8080` هستند. Nginx براساس Host، frontend مستقل را انتخاب می‌کند. مسیر `/api/v1` به Go API می‌رسد.
- فقط Nginx روی loopback میزبان publish می‌شود. PostgreSQL، Redis، MinIO، Site، Staff، API و Worker روی شبکه خصوصی‌اند. پورت اختیاری از `BITA_DEV_PORT` خوانده می‌شود و در [.env.example](../.env.example) نمونه دارد.
- هر frontend Dockerfile چندمرحله‌ای و runtime غیر root خودش را دارد. API، Worker و job یک‌باره bootstrap از یک Image با فرمان مستقل استفاده می‌کنند. Bootstrap پس از سلامت سرویس‌ها، migration و seed ساختگی را انجام می‌دهد. شکست با `Exited (1)` در `ps -a` ثبت می‌شود و Compose API و Worker را شروع نمی‌کند. API و Worker در restart موتور Docker نیز آماده‌بودن schema و وابستگی‌ها را پیش از پردازش بررسی می‌کنند.
- Redis AOF و Volumeهای PostgreSQL، Redis و MinIO داده‌ها را نگه می‌دارند. Volume محلی `local-keys` کلیدهای تصادفی هویت و رمزنگاری تنظیمات را حفظ می‌کند. API و Worker آن را فقط‌خواندنی mount می‌کنند. مقادیر صریح محیط بر کلیدهای فایل تقدم دارند.
- Imageهای پایه با digest و MinIO با تگ منبع و SHA-256 ثابت شده‌اند. اولین build برای دریافت Image پایه، dependency و منبع MinIO به شبکه نیاز دارد. runner و داده نمونه بعد از build در شبکه خصوصی کار می‌کنند.
- مقادیر `bita-development-fixture` در Compose صرفاً ورودی ساختگی این استک توسعه هستند. Imageها آن مقادیر و فایل‌های env محلی را در build دریافت نمی‌کنند.
- WebSocket و upload با پیشوند `/api/v1/_foundation/` برای smoke طراحی شده‌اند. فقط build tag توسعه و `BITA_ENV=development` آن‌ها را فعال می‌کند. upload fixture در bucket خصوصی با سقف ۵۰٬۰۰۰٬۰۰۰ بایت مرحله‌بندی می‌شود.

برای اجرای مستقیم Backend در توسعه، از `BITA_ENV=development` و Build Tag `foundationdev` برای `./cmd/db up` و `./cmd/api` استفاده کنید. Mockها با هر دو پرچم مستقل فعال می‌شوند و به اکانت‌های Seed شده همان دیتابیس متکی‌اند.

## ورود آزمایشی در Codespaces

Compose را در Codespace اجرا کنید. روی سیستم خود، با GitHub CLI پورت Nginx را به‌صورت خصوصی forward کنید. درگاه محلی هر دو میزبان را با همان Origin و Cookie مستقل نگه می‌دارد.

```bash
gh codespace ports forward 8080:8080 -c YOUR_CODESPACE
```

در مرورگر محلی، بیمار از `http://bita.localhost:8080/fa/portal/login` و کارکنان از `http://panel.bita.localhost:8080/fa/login` وارد می‌شوند. اگر `BITA_DEV_PORT` را تغییر دادید، شماره پورت هر دو سوی forward و آدرس‌ها را با همان مقدار تنظیم کنید. دسترسی Development Access را روی همان پورت خصوصی استفاده کنید. [حساب‌ها و روش ورود](../README_FA.md)

## بازآزمایی

این فرمان‌ها برای پروژه موقت با داده ساختگی‌اند و `--restart` روند restart سرویس و بقای سه volume را بررسی می‌کند.

```bash
docker compose -p foundation-smoke up --build --wait
node scripts/smoke-compose.mjs --project foundation-smoke --restart
docker compose -p foundation-smoke down
```

[Compose startup order و condition](https://docs.docker.com/compose/how-tos/startup-order/) · [شبکه خصوصی Compose](https://docs.docker.com/compose/how-tos/networking/)
