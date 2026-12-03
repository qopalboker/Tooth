package notifications

import "errors"

type localizedText struct {
	fa string
	en string
}

var eventTexts = map[string]localizedText{
	"booking_registered": {
		"درخواست رزرو شما ثبت و برای بررسی ارسال شد. ثبت درخواست به معنی تأیید نوبت نیست.",
		"Your booking request was submitted for review. Submission does not confirm an appointment.",
	},
	"booking_confirmed": {
		"نوبت شما تأیید شد.",
		"Your appointment was confirmed.",
	},
	"booking_rejected": {
		"درخواست رزرو شما رد و لغو شد.",
		"Your booking request was declined and cancelled.",
	},
	"time_changed": {
		"زمان نوبت شما تغییر کرد و زمان جدید تأیید شد.",
		"Your appointment was moved and the new time was confirmed.",
	},
	"reschedule_pending": {
		"درخواست تغییر زمان شما ثبت شد. زمان پیشنهادی در انتظار تأیید است.",
		"Your rescheduling request was submitted. The proposed time is pending approval.",
	},
	"reschedule_rejected": {
		"درخواست تغییر زمان شما تأیید نشد.",
		"Your rescheduling request was declined.",
	},
	"cancellation_rejected": {
		"درخواست لغو نوبت شما رد شد.",
		"Your cancellation request was declined.",
	},
	"appointment_cancelled": {
		"نوبت شما لغو شد.",
		"Your appointment was cancelled.",
	},
	"booking_cancelled": {
		"درخواست رزرو شما لغو شد.",
		"Your booking request was cancelled.",
	},
	"appointment_reminder": {
		"یادآوری نوبت تأییدشده شما.",
		"A reminder about your confirmed appointment.",
	},
}

func messageText(kind, locale string) (string, error) {
	if kind == "chat_unread_first" || kind == "chat_unread_second" {
		if locale == "en" {
			return "You have an unread message from Dr. Mirsoltani. Sign in to your account to read it.", nil
		}
		return "شما یک پیام خوانده\u200cنشده از دکتر میرسلطانی دارید. برای مشاهده پیام، وارد حساب کاربری خود شوید.", nil
	}
	message, ok := eventTexts[kind]
	if !ok {
		return "", errors.New("unknown patient SMS template")
	}
	if locale == "en" {
		return message.en + " Sign in to your account for details.", nil
	}
	return message.fa + " برای مشاهده جزئیات، وارد حساب کاربری خود شوید.", nil
}
