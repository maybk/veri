package deepseek

import (
	"fmt"
	"time"
	"unicode"
)

// DeepSeek latest_reminder 官方协议要求的中文星期与语言枚举（非用户终端 UI 文案）。
var zhWeekdays = [7]string{"星期日", "星期一", "星期二", "星期三", "星期四", "星期五", "星期六"}

const (
	reminderLangZH = "中文"
	reminderLangEN = "English"
)

// formatLatestReminder 按 DeepSeek 官方 `<date>,<weekday>,,Web,<language>` 协议格式构造 UTC 日期语境，与路由层时间约束保持同一基准。
func formatLatestReminder(now time.Time, question string) string {
	u := now.UTC()
	dateStr := u.Format("2006-01-02")
	if containsHan(question) {
		return fmt.Sprintf("%s,%s,,Web,%s", dateStr, zhWeekdays[u.Weekday()], reminderLangZH)
	}
	return fmt.Sprintf("%s,%s,,Web,%s", dateStr, u.Weekday().String(), reminderLangEN)
}

func containsHan(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}
