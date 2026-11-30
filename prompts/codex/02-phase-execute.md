# Prompt 02 — اجرای خودکار فقط در فاز تأییدشده

مالک پروژه اجرای فاز مشخص‌شده را تأیید کرده است. فقط همان فاز را تا Phase Gate اجرا کن.

برای هر بار فقط یک Task ID را اجرا کن: Task Card را بخوان؛ برنامه و فایل‌های مورد تغییر را اعلام کن؛ فقط همان تسک را پیاده‌سازی کن؛ تست‌های جدید و مرتبط را بنویس و اجرا کن؛ formatter/linter/typecheck/build مربوط را اجرا کن؛ diff و permission/security/migration/scope را بازبینی کن؛ Task Card و Roadmap و backlog را با شواهد واقعی به‌روز کن؛ در صورت موفقیت commit محلی مستقل بساز. سپس تسک Ready بعدی همان فاز را بردار.

با اولین تست شکست‌خورده حل‌نشده، تصمیم باز مسدودکننده، نیاز به secret/network/dependency جدید بدون مجوز، SMS/payment/refund واقعی، migration مخرب، داده واقعی، Production/DNS/remote Git یا ابهام در مرجع محصول متوقف شو.

وقتی تمام تسک‌های فاز Done یا Blocked مستند شدند، هیچ تسکی از فاز بعد را شروع نکن. گزارش Phase Gate را در `harness/phase-gates/` آماده کن و منتظر تأیید مالک بمان.
