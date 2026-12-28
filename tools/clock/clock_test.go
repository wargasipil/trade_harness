package clock

import (
	"context"
	"testing"
	"time"
)

func TestAt(t *testing.T) {
	got := At(time.Date(2026, 12, 28, 17, 30, 0, 0, time.UTC))
	want := Now{UTC: "2026-12-28T17:30:00Z", WIB: "2026-12-29T00:30:00+07:00", WIBClock: "00:30:00", WIBDate: "2026-12-29", WIBWeekday: "Tuesday", Unix: 1798479000}
	if got != want {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
	tool := Tool(func() time.Time { return time.Unix(0, 0) })
	v, err := tool.Handler(context.Background(), nil)
	if err != nil || v.(Now).WIBClock != "07:00:00" || !tool.ReadOnly {
		t.Fatalf("%+v %v", v, err)
	}
}
