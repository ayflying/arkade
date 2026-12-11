package agents

import (
	"testing"

	"arkade/hub/internal/store"
)

func TestParseHostHistoryWindow(t *testing.T) {
	now := int64(1_800_000_000)

	// 默认最近 24 小时
	from, to, err := parseHostHistoryWindow("", "", now)
	if err != nil {
		t.Fatalf("默认窗口应成功: %v", err)
	}
	if to != now || from != now-24*3600 {
		t.Fatalf("默认窗口应为最近 24h，实际 [%d, %d]", from, to)
	}

	// 超过 30 天时自动夹紧到 30 天保留边界
	from, to, err = parseHostHistoryWindow("1000000000", "", now)
	if err != nil {
		t.Fatalf("超长起始时间应被夹紧而非报错: %v", err)
	}
	wantEarliest := now - int64(store.HostMetricRetentionDays)*86400
	if from != wantEarliest || to != now {
		t.Fatalf("应夹紧到 30 天，实际 from=%d want=%d", from, wantEarliest)
	}

	// 未来 to 自动夹紧到 now
	from, to, err = parseHostHistoryWindow("", "9999999999", now)
	if err != nil || to != now {
		t.Fatalf("未来结束时间应夹紧到 now，实际 to=%d err=%v", to, err)
	}

	// 非法参数与倒置区间必须报错
	if _, _, err := parseHostHistoryWindow("abc", "", now); err == nil {
		t.Fatal("非法 from 应返回错误")
	}
	if _, _, err := parseHostHistoryWindow("1799990000", "1799980000", now); err == nil {
		t.Fatal("from >= to 应返回错误")
	}
}
