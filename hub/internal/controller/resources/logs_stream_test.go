package resources

import (
	"reflect"
	"testing"
)

func TestDiffAppendedLogLines(t *testing.T) {
	cases := []struct {
		name string
		prev []string
		curr []string
		want []string
	}{
		{
			name: "无变化返回空",
			prev: []string{"a", "b", "c"},
			curr: []string{"a", "b", "c"},
			want: nil,
		},
		{
			name: "尾部追加新行",
			prev: []string{"a", "b"},
			curr: []string{"a", "b", "c", "d"},
			want: []string{"c", "d"},
		},
		{
			name: "固定窗口向前滑动",
			prev: []string{"1", "2", "3", "4"},
			curr: []string{"3", "4", "5", "6"},
			want: []string{"5", "6"},
		},
		{
			name: "完全滚动无重叠返回整批",
			prev: []string{"1", "2"},
			curr: []string{"9", "10"},
			want: []string{"9", "10"},
		},
		{
			name: "首次为空返回全部",
			prev: nil,
			curr: []string{"hello"},
			want: []string{"hello"},
		},
		{
			name: "当前为空返回 nil",
			prev: []string{"a"},
			curr: nil,
			want: nil,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := diffAppendedLogLines(tc.prev, tc.curr)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got=%v want=%v", got, tc.want)
			}
		})
	}
}
