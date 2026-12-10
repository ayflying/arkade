package compose

import (
	"slices"
	"strings"
	"testing"
)

func TestMergeEnvPreservesUnchangedBytes(t *testing.T) {
	original := "\ufeff# settings\r\nPASSWORD='keep\r\nNOT_A_KEY=inside'\r\nexport LOG_LEVEL = info # note\r\nX=${OTHER}"
	got, keys, err := MergeEnv(original, map[string]string{"LOG_LEVEL": "debug", "TZ": "Asia/Shanghai"})
	want := "\ufeff# settings\r\nPASSWORD='keep\r\nNOT_A_KEY=inside'\r\nexport LOG_LEVEL = \"debug\" # note\r\nX=${OTHER}\r\nTZ=\"Asia/Shanghai\"\r\n"
	if err != nil || got != want || !slices.Equal(keys, []string{"LOG_LEVEL", "TZ"}) {
		t.Fatalf("unexpected merge: %q, %v, %v", got, keys, err)
	}
}

func TestMergeEnvLiteralAndNoOp(t *testing.T) {
	value := "${SECRET} # value\nINJECTED=yes\\\""
	got, keys, err := MergeEnv("X=${SECRET}\n", map[string]string{"X": value})
	if err != nil || got != "X=\"$${SECRET} # value\\nINJECTED=yes\\\\\\\"\"\n" || !slices.Equal(keys, []string{"X"}) {
		t.Fatalf("unexpected literal: %q, %v, %v", got, keys, err)
	}
	next, keys, err := MergeEnv(got, map[string]string{"X": value})
	if err != nil || next != got || len(keys) != 0 {
		t.Fatalf("literal repeated update should be a no-op: %q, %v, %v", next, keys, err)
	}
}

func TestMergeEnvRejectsAmbiguousOrInvalidInput(t *testing.T) {
	for _, tc := range []struct{ existing, key, value string }{
		{"X=private-marker\nX=other\n", "Y", "valid"},
		{"X='private-marker\n", "Y", "valid"},
		{"X=private-marker\n", "BAD-NAME", "valid"},
		{"X=private-marker\n", "Y", "private-marker\x00"},
	} {
		got, keys, err := MergeEnv(tc.existing, map[string]string{tc.key: tc.value})
		if err == nil || got != "" || len(keys) != 0 || strings.Contains(err.Error(), "private-marker") {
			t.Fatal("expected safe failure with no partial output")
		}
	}
}

func TestListEnvKeysReturnsSortedUniqueKeysWithoutValues(t *testing.T) {
	src := "\ufeff# comment\r\nexport B_KEY = 'line1\r\nFAKE=inside'\r\nA_KEY=1 # note\r\nC_KEY: two\r\nA_KEY=duplicate\r\n"
	keys, err := ListEnvKeys(src)
	if err != nil || !slices.Equal(keys, []string{"A_KEY", "B_KEY", "C_KEY"}) {
		t.Fatalf("unexpected keys: %v, %v", keys, err)
	}
	empty, err := ListEnvKeys("")
	if err != nil || empty == nil || len(empty) != 0 {
		t.Fatalf("empty env should return non-nil empty slice: %#v, %v", empty, err)
	}
	if _, err := ListEnvKeys("BAD='unclosed-secret\n"); err == nil || strings.Contains(err.Error(), "unclosed-secret") {
		t.Fatalf("broken dotenv should fail safely without echoing value: %v", err)
	}
}

func TestPatchEnvSupportsAddUpdateDelete(t *testing.T) {
	original := "\ufeff# keep comment\nKEEP='multi\nNOT_KEY=1'\nDROP=old\nEDIT=before\nLAST=tail"
	got, changed, deleted, err := PatchEnv(original, map[string]string{"EDIT": "after", "ADDED": "new"}, []string{"DROP", "MISSING"})
	want := "\ufeff# keep comment\nKEEP='multi\nNOT_KEY=1'\nEDIT=\"after\"\nLAST=tail\nADDED=\"new\"\n"
	if err != nil || got != want || !slices.Equal(changed, []string{"ADDED", "EDIT"}) || !slices.Equal(deleted, []string{"DROP"}) {
		t.Fatalf("unexpected patch: got=%q changed=%v deleted=%v err=%v", got, changed, deleted, err)
	}

	// 删除仅剩 BOM 的场景应规整为空字符串。
	cleared, changed, deleted, err := PatchEnv("\ufeffONLY=1\n", nil, []string{"ONLY"})
	if err != nil || cleared != "" || len(changed) != 0 || !slices.Equal(deleted, []string{"ONLY"}) {
		t.Fatalf("unexpected clear: got=%q changed=%v deleted=%v err=%v", cleared, changed, deleted, err)
	}

	// 同一个键不能同时更新和删除。
	if _, _, _, err := PatchEnv("A=1\n", map[string]string{"A": "2"}, []string{"A"}); err == nil {
		t.Fatal("expected overlap error when key is in both updates and deletes")
	}
	// 删除不存在的键应为无操作。
	noop, changed, deleted, err := PatchEnv("A=1\n", nil, []string{"NO_SUCH_KEY"})
	if err != nil || noop != "A=1\n" || len(changed) != 0 || len(deleted) != 0 {
		t.Fatalf("unexpected delete noop: %q %v %v %v", noop, changed, deleted, err)
	}
}
