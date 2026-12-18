package k8s

import (
	"strings"
	"testing"
)

func TestRenderK8sTemplate(t *testing.T) {
	env := `
# 注释行
IMAGE_TAG=1.27.4
export DB_PASSWORD="p@ss#word"
EMPTY_VAL=
SINGLE_QUOTED='hello world'
INLINE_COMMENT=abc # 尾注释
`
	tmpl := `apiVersion: apps/v1
kind: Deployment
metadata:
  name: web
spec:
  template:
    spec:
      containers:
        - name: app
          image: nginx:${IMAGE_TAG}
          env:
            - name: PASS
              value: "${DB_PASSWORD}"
            - name: FALLBACK1
              value: "${EMPTY_VAL:-def1}"
            - name: FALLBACK2
              value: "${EMPTY_VAL-def2}"
            - name: UNSET_DEF
              value: "${UNSET_VAR:-fallback}"
            - name: UNSET_KEEP
              value: "${POD_NAME}"
            - name: LITERAL_DOLLAR
              value: "$host $$100"
            - name: QUOTED
              value: "${SINGLE_QUOTED}-${INLINE_COMMENT}"
`
	out, err := renderK8sTemplate(tmpl, env)
	if err != nil {
		t.Fatalf("renderK8sTemplate 失败: %v", err)
	}
	for _, want := range []string{
		`image: nginx:1.27.4`,
		`value: "p@ss#word"`,
		`value: "def1"`,
		`value: ""`,
		`value: "fallback"`,
		`value: "${POD_NAME}"`,
		`value: "$host $100"`,
		`value: "hello world-abc"`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("期望包含 %q，实际输出:\n%s", want, out)
		}
	}

	if _, err := renderK8sTemplate(`value: "${MISSING:?必须提供密钥}"`, env); err == nil || !strings.Contains(err.Error(), "必须提供密钥") {
		t.Fatalf("必填校验应报错，实际: %v", err)
	}
}
