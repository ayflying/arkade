package stacks

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestPreviewBackupScheduleValidAndInvalid(t *testing.T) {
	cst := time.FixedZone("CST", 8*3600)
	base := time.Date(2026, 12, 8, 2, 0, 0, 0, cst)

	okRes := buildBackupSchedulePreview("15 4 * * 1,3,5", 5, base)
	if !okRes.Valid {
		t.Fatalf("合法 Cron 应返回 valid=true: %+v", okRes)
	}
	if len(okRes.UpcomingRuns) != 5 {
		t.Fatalf("期望 5 次预计执行时间，实际 %d", len(okRes.UpcomingRuns))
	}
	if okRes.ServerTimezone != "CST (UTC+08:00)" || okRes.ServerOffsetSeconds != 8*3600 {
		t.Fatalf("服务器时区信息异常: %+v", okRes)
	}
	for i, ts := range okRes.UpcomingRuns {
		tm := time.Unix(ts, 0).In(cst)
		if tm.Hour() != 4 || tm.Minute() != 15 {
			t.Fatalf("第 %d 次触发时刻未按服务器时区对齐: %v", i, tm)
		}
		if i > 0 && ts <= okRes.UpcomingRuns[i-1] {
			t.Fatalf("预计执行时间应严格递增: %+v", okRes.UpcomingRuns)
		}
	}

	badRes := buildBackupSchedulePreview("99 4 * * *", 5, base)
	if badRes.Valid || badRes.Error == "" {
		t.Fatalf("非法 Cron 应标记 valid=false 并给出错误原因: %+v", badRes)
	}
}

func TestBackupImportValidationHelpers(t *testing.T) {
	if v, err := parseBoolQuery("", true); err != nil || !v {
		t.Fatalf("空值应回退默认值 true: %v %v", v, err)
	}
	if v, err := parseBoolQuery("false", true); err != nil || v {
		t.Fatalf("false 解析异常: %v %v", v, err)
	}
	if _, err := parseBoolQuery("invalid", false); err == nil {
		t.Fatalf("非法布尔值应报错")
	}

	req := httptest.NewRequest(http.MethodPost, "/import", strings.NewReader("abc"))
	req.Header.Set("X-Archive-Size", "3")
	if sz, err := backupImportArchiveSize(req); err != nil || sz != 3 {
		t.Fatalf("期望大小 3，实际 %d %v", sz, err)
	}

	mismatch := httptest.NewRequest(http.MethodPost, "/import", strings.NewReader("abc"))
	mismatch.Header.Set("X-Archive-Size", "10")
	if _, err := backupImportArchiveSize(mismatch); err == nil {
		t.Fatalf("长度不一致应拒绝")
	}
}
