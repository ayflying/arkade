// Package backupsched 实现编排定时备份的 5 段 Cron 解析与后台调度器。
package backupsched

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// CronSpec 表示已解析的标准 5 段 Cron 表达式（分 时 日 月 周）。
type CronSpec struct {
	minute [60]bool
	hour   [24]bool
	dom    [32]bool // 1..31
	month  [13]bool // 1..12
	dow    [7]bool  // 0..6 (0=周日)
}

// ParseCron 解析标准 5 段 Cron 表达式：`<分> <时> <日> <月> <周>`。
//
// 支持 `*`、`*/n`、`a`、`a-b`、`a-b/n` 及逗号组合；周字段支持 `0` 与 `7` 均代表周日。
// 不引入第三方依赖，确保零供应链风险且行为完全确定。
func ParseCron(expr string) (*CronSpec, error) {
	fields := strings.Fields(strings.TrimSpace(expr))
	if len(fields) != 5 {
		return nil, fmt.Errorf("Cron 表达式必须包含 5 个字段（分 时 日 月 周），例如 0 3 * * *")
	}
	spec := &CronSpec{}
	if err := parseField(fields[0], 0, 59, false, spec.minute[:]); err != nil {
		return nil, fmt.Errorf("分钟字段无效: %w", err)
	}
	if err := parseField(fields[1], 0, 23, false, spec.hour[:]); err != nil {
		return nil, fmt.Errorf("小时字段无效: %w", err)
	}
	if err := parseField(fields[2], 1, 31, false, spec.dom[:]); err != nil {
		return nil, fmt.Errorf("日期字段无效: %w", err)
	}
	if err := parseField(fields[3], 1, 12, false, spec.month[:]); err != nil {
		return nil, fmt.Errorf("月份字段无效: %w", err)
	}
	if err := parseField(fields[4], 0, 7, true, spec.dow[:]); err != nil {
		return nil, fmt.Errorf("星期字段无效: %w", err)
	}
	return spec, nil
}

func parseField(raw string, minVal, maxVal int, wrapSevenToZero bool, dst []bool) error {
	parts := strings.Split(raw, ",")
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			return fmt.Errorf("包含空项")
		}
		step := 1
		rangePart := part
		if strings.Contains(part, "/") {
			kv := strings.Split(part, "/")
			if len(kv) != 2 {
				return fmt.Errorf("步长语法错误: %s", part)
			}
			rangePart = kv[0]
			n, err := strconv.Atoi(kv[1])
			if err != nil || n <= 0 {
				return fmt.Errorf("步长必须为正整数: %s", part)
			}
			step = n
		}

		start, end := minVal, maxVal
		if wrapSevenToZero && rangePart == "*" {
			end = 6
		} else if rangePart != "*" {
			if strings.Contains(rangePart, "-") {
				bounds := strings.Split(rangePart, "-")
				if len(bounds) != 2 {
					return fmt.Errorf("区间语法错误: %s", part)
				}
				a, err1 := strconv.Atoi(bounds[0])
				b, err2 := strconv.Atoi(bounds[1])
				if err1 != nil || err2 != nil || a < minVal || b > maxVal || a > b {
					return fmt.Errorf("取值越界（允许 %d..%d）: %s", minVal, maxVal, part)
				}
				start, end = a, b
			} else {
				v, err := strconv.Atoi(rangePart)
				if err != nil || v < minVal || v > maxVal {
					return fmt.Errorf("取值越界（允许 %d..%d）: %s", minVal, maxVal, part)
				}
				start, end = v, v
			}
		}

		for v := start; v <= end; v += step {
			idx := v
			if wrapSevenToZero && idx == 7 {
				idx = 0
			}
			dst[idx] = true
		}
	}
	return nil
}

// Next 返回严格晚于 after 的下一次匹配时刻（按分钟精度向上取整）；若 4 年内无匹配则返回零值。
func (s *CronSpec) Next(after time.Time) time.Time {
	t := after.Truncate(time.Minute).Add(time.Minute)
	limit := t.AddDate(4, 0, 0)
	for !t.After(limit) {
		if !s.month[int(t.Month())] {
			t = time.Date(t.Year(), t.Month()+1, 1, 0, 0, 0, 0, t.Location())
			continue
		}
		if !s.dom[t.Day()] || !s.dow[int(t.Weekday())] {
			t = time.Date(t.Year(), t.Month(), t.Day()+1, 0, 0, 0, 0, t.Location())
			continue
		}
		if !s.hour[t.Hour()] {
			t = time.Date(t.Year(), t.Month(), t.Day(), t.Hour()+1, 0, 0, 0, t.Location())
			continue
		}
		if !s.minute[t.Minute()] {
			t = t.Add(time.Minute)
			continue
		}
		return t
	}
	return time.Time{}
}
