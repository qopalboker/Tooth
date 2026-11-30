# AUTH-002 — ورود کارکنان و نشست مستقل

- **فاز:** ۲ — هویت و پنل‌ها
- **وضعیت اولیه:** Backlog
- **وابستگی:** INF-004, INF-005

## هدف
ورود username/password را فقط در پنل کارکنان بساز.

## محدوده کار
StaffAccount، Argon2id، login/logout، session rotation، lockout/rate-limit و جداسازی cookie/session از بیمار.

## معیارهای پذیرش
- [ ] ورود staff در رابط بیمار نمایش داده نشود؛ حساب توسط سوپرادمین مدیریت شود؛ password خام هرگز ذخیره/log نشود.

## تست‌های موردنیاز
تست brute-force controls، session fixation، logout و جداسازی نشست‌ها.

## شرط توقف
اگر اجرای درست تسک به یک تصمیم باز وابسته است، حدس نزن؛ وضعیت را Blocked کن و تصمیم لازم را در گزارش بنویس.

## گزارش اجرا (توسط عامل تکمیل شود)
- فایل‌های تغییرکرده:
- Migration/API/Event جدید:
- دستورهای اجراشده و نتیجه:
- ریسک/تصمیم باز:
- Commit:
- وضعیت نهایی: Backlog / In Progress / Blocked / Review / Done
