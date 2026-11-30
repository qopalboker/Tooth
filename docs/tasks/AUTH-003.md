# AUTH-003 — RBAC و Permission Enforcement

- **فاز:** ۲ — هویت و پنل‌ها
- **وضعیت اولیه:** Backlog
- **وابستگی:** AUTH-002, SET-003

## هدف
مجوزها را در Backend اعمال کن و UI را با آن همگام کن.

## محدوده کار
role/permission registry، middleware/policy، مجوزهای patient.read، attachment.read، appointment.approve، internal_note.create و wallet.read پس از تصمیم.

## معیارهای پذیرش
- [ ] هر endpoint و WebSocket subscription مجوز سمت سرور داشته باشد؛ پنهان‌کردن دکمه تنها کنترل نباشد؛ denialها تست شوند.

## تست‌های موردنیاز
تست ماتریسی تمام نقش‌ها برای مجوز مجاز/غیرمجاز.

## شرط توقف
اگر اجرای درست تسک به یک تصمیم باز وابسته است، حدس نزن؛ وضعیت را Blocked کن و تصمیم لازم را در گزارش بنویس.

## گزارش اجرا (توسط عامل تکمیل شود)
- فایل‌های تغییرکرده:
- Migration/API/Event جدید:
- دستورهای اجراشده و نتیجه:
- ریسک/تصمیم باز:
- Commit:
- وضعیت نهایی: Backlog / In Progress / Blocked / Review / Done
