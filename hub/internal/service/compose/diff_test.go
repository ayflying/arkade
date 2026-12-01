package compose

import (
	"strings"
	"testing"
)

func TestComputeTextDiffIdenticalAndModified(t *testing.T) {
	same := ComputeTextDiff("a: 1\nb: 2\n", "a: 1\nb: 2\n")
	if same.Changed || same.AddedLines != 0 || same.RemovedLines != 0 || len(same.Lines) != 2 {
		t.Fatalf("相同文本 Diff 异常: %+v", same)
	}

	diff := ComputeTextDiff(
		"services:\n  web:\n    image: nginx:1.25\n    ports:\n      - 80:80\n",
		"services:\n  web:\n    image: nginx:1.27\n    restart: always\n    ports:\n      - 80:80\n",
	)
	if !diff.Changed {
		t.Fatal("修改后 Changed 应为 true")
	}
	if diff.RemovedLines != 1 || diff.AddedLines != 2 {
		t.Fatalf("增删行统计不符: +%d -%d (%+v)", diff.AddedLines, diff.RemovedLines, diff.Lines)
	}
}

func TestComputeEnvDiffMasksSecrets(t *testing.T) {
	res := ComputeEnvDiff(
		"PORT=8080\nDB_PASSWORD=super-secret-1\nOLD_FLAG=1\n",
		"PORT=9090\nDB_PASSWORD=super-secret-2\nNEW_KEY=xyz\n",
	)
	if !res.Changed || len(res.Items) != 4 {
		t.Fatalf("环境变量差异条数不符: %+v", res)
	}
	for _, it := range res.Items {
		if it.Key == "DB_PASSWORD" {
			if strings.Contains(it.OldPreview, "super-secret") || strings.Contains(it.NewPreview, "super-secret") {
				t.Fatalf("敏感密码不应明文出现在摘要预览里: %+v", it)
			}
		}
		if it.Key == "NEW_KEY" && strings.Contains(it.NewPreview, "xyz") {
			t.Fatalf("含 KEY 的变量应脱敏: %+v", it)
		}
		if it.Key == "PORT" && (it.OldPreview != "8080" || it.NewPreview != "9090") {
			t.Fatalf("普通变量应保留可读值: %+v", it)
		}
	}
}
