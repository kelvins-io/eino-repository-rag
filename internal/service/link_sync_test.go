package service

import (
	"testing"
)

func TestSyncResultMessage(t *testing.T) {
	cases := []struct {
		name string
		in   SyncResult
		want string
	}{
		{
			name: "changed only",
			in:   SyncResult{Changed: 2},
			want: "已触发 2 个文档更新并重建索引",
		},
		{
			name: "unchanged only",
			in:   SyncResult{Unchanged: 3},
			want: "内容均未变化（3 个）",
		},
		{
			name: "mixed",
			in:   SyncResult{Changed: 1, Unchanged: 2, Skipped: 1},
			want: "已触发 1 个更新，未变 2 个，跳过 1 个",
		},
		{
			name: "skipped only",
			in:   SyncResult{Skipped: 4},
			want: "未同步任何文档（跳过 4 个）",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := syncResultMessage(&tc.in)
			if got != tc.want {
				t.Fatalf("got %q want %q", got, tc.want)
			}
		})
	}
}
