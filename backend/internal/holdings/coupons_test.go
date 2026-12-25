package holdings

import (
	"testing"
	"time"
)

func day(s string) time.Time { t, _ := time.Parse(time.DateOnly, s); return t }

func TestCouponDates(t *testing.T) {
	got := couponDates(day("2030-08-31"), 2, day("2029-01-01"), day("2030-03-01"))
	want := []string{"2029-02-28", "2029-08-31", "2030-02-28"}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for i := range want {
		if got[i].Format(time.DateOnly) != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
	if g, n := couponMinor("12000000", "6.25", 12); g != 62500 || n != 56250 {
		t.Fatalf("coupon = %d/%d", g, n)
	}
}
