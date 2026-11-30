# CHAT-003 — WebSocket، پیام زنده و بازیابی

- **فاز:** ۴ — چت و رسانه
- **وضعیت اولیه:** Backlog
- **وابستگی:** CHAT-001, CHAT-002, SET-005

## هدف
قابلیت پیام‌رسانی Real-time را پیاده کن.

## محدوده کار
WebSocket auth، send/receive، event IDs، ACK، read receipts، typing/presence در صورت نیاز، reconnect و sync پس از قطع اتصال.

## معیارهای پذیرش
- [ ] پیام قبل از broadcast پایدار ذخیره شود؛ duplicate event کنترل شود؛ بعد از reconnect تاریخچه با سرور همگام شود.

## تست‌های موردنیاز
تست multi-client، قطع و وصل شبکه، duplicate delivery و ordering.

## شرط توقف
اگر اجرای درست تسک به یک تصمیم باز وابسته است، حدس نزن؛ وضعیت را Blocked کن و تصمیم لازم را در گزارش بنویس.

## گزارش اجرا (توسط عامل تکمیل شود)
- فایل‌های تغییرکرده:
- Migration/API/Event جدید:
- دستورهای اجراشده و نتیجه:
- ریسک/تصمیم باز:
- Commit:
- وضعیت نهایی: Backlog / In Progress / Blocked / Review / Done
