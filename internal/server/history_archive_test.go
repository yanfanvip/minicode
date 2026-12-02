package server

import (
	"testing"
	"time"
)

func TestSessionArchived(t *testing.T) {
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	day := 24 * time.Hour

	cases := []struct {
		name         string
		lastActivity int64
		want         bool
	}{
		{"零活动时间不归档", 0, false},
		{"刚活跃不归档", now.UnixMilli(), false},
		{"6 天前活跃不归档", now.Add(-6 * day).UnixMilli(), false},
		{"7 天整不归档（边界含 7 天）", now.Add(-7 * day).UnixMilli(), false},
		{"7 天零 1 秒归档", now.Add(-7*day - time.Second).UnixMilli(), true},
		{"30 天前归档", now.Add(-30 * day).UnixMilli(), true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := sessionArchived(c.lastActivity, now); got != c.want {
				t.Errorf("sessionArchived() = %v, want %v", got, c.want)
			}
		})
	}
}
