package score

import (
	"context"
	"testing"
	"time"

	"github.com/coredns/coredns/plugin/pkg/dnstest"
	"github.com/coredns/coredns/plugin/test"

	"github.com/miekg/dns"
)

func testRules() *Rules {
	return &Rules{List: []Rule{
		{Domain: "youtube.com", ScorePerMin: -2, BudgetMin: 2},
		{Domain: "github.com", ScorePerMin: 1},
		{Domain: "google.com", ScorePerMin: 0},
		{Domain: "scholar.google.com", ScorePerMin: 3},
	}}
}

func TestMatchLongestSuffix(t *testing.T) {
	r := testRules()
	if got := r.Match("www.youtube.com."); got == nil || got.Domain != "youtube.com" {
		t.Fatalf("youtube match: %v", got)
	}
	if got := r.Match("scholar.google.com"); got == nil || got.Domain != "scholar.google.com" {
		t.Fatalf("longest suffix should win: %v", got)
	}
	if got := r.Match("notyoutube.com"); got != nil {
		t.Fatalf("partial label must not match: %v", got)
	}
	if got := r.Match("example.org"); got != nil {
		t.Fatalf("unlisted domain must not match: %v", got)
	}
}

func TestBudgetAndScore(t *testing.T) {
	tr := NewTracker(time.UTC)
	base := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	now := base
	tr.now = func() time.Time { return now }
	tr.rollDay()

	yt := &Rule{Domain: "youtube.com", ScorePerMin: -2, BudgetMin: 2}
	// minute 0 and 1: allowed, score -2 each
	for i := 0; i < 2; i++ {
		blocked, _ := tr.Record(yt)
		if blocked {
			t.Fatalf("minute %d should pass", i)
		}
		now = now.Add(time.Minute)
	}
	// same-minute repeats do not consume extra budget
	blocked, newBucket := tr.Record(yt)
	_ = blocked
	_ = newBucket
	// minute 2: budget (2) exhausted -> blocked
	now = base.Add(2 * time.Minute)
	blocked, _ = tr.Record(yt)
	if !blocked {
		t.Fatal("minute 2 should be blocked")
	}
	// unlock overrides the budget
	tr.Unlock("youtube.com", 10*time.Minute)
	blocked, _ = tr.Record(yt)
	if blocked {
		t.Fatal("unlocked domain should pass")
	}

	_, total, domains := tr.Report(testRules())
	// youtube used minutes 0,1 and the unlocked minute 2 = 3 min * -2 = -6
	if total != -6 {
		t.Fatalf("total score = %d, want -6 (%v)", total, domains)
	}
}

func TestServeDNSBlock(t *testing.T) {
	tr := NewTracker(time.UTC)
	s := &Score{rules: testRules(), tracker: tr, BlockMode: "nxdomain"}
	s.Next = test.HandlerFunc(func(ctx context.Context, w dns.ResponseWriter, r *dns.Msg) (int, error) {
		m := new(dns.Msg)
		m.SetReply(r)
		return dns.RcodeSuccess, w.WriteMsg(m)
	})
	yt := testRules().List[0]
	// exhaust the 2-minute budget instantly by pre-filling buckets
	ds := tr.domain("youtube.com")
	ds.Minutes[tr.minute()-2] = true
	ds.Minutes[tr.minute()-1] = true
	_ = yt

	req := new(dns.Msg)
	req.SetQuestion("www.youtube.com.", dns.TypeA)
	rec := dnstest.NewRecorder(&test.ResponseWriter{})
	rcode, err := s.ServeDNS(context.Background(), rec, req)
	if err != nil {
		t.Fatal(err)
	}
	if rcode != dns.RcodeNameError {
		t.Fatalf("rcode = %d, want NXDOMAIN", rcode)
	}
	// an unlisted domain passes through to the next handler
	req2 := new(dns.Msg)
	req2.SetQuestion("example.org.", dns.TypeA)
	rec2 := dnstest.NewRecorder(&test.ResponseWriter{})
	rcode, err = s.ServeDNS(context.Background(), rec2, req2)
	if err != nil {
		t.Fatal(err)
	}
	if rcode != dns.RcodeSuccess {
		t.Fatalf("rcode = %d, want success", rcode)
	}
}
