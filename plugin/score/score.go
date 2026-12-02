// Package score is a CoreDNS plugin that turns DNS queries into a daily
// score: domains listed in a rules file earn or lose points per minute of
// use, and domains with a daily minute budget are blocked once the budget
// is spent.
package score

import (
	"context"
	"os"
	"sync"
	"time"

	"github.com/coredns/coredns/plugin"
	"github.com/coredns/coredns/request"

	"github.com/miekg/dns"
)

type Score struct {
	Next plugin.Handler

	RulesPath string
	StatePath string
	HTTPAddr  string // "" disables the dashboard/API
	BlockMode string // "nxdomain" (default) or "zero"
	Timezone  string

	mu         sync.Mutex
	rules      *Rules
	rulesMtime time.Time
	tracker    *Tracker
	lastSave   time.Time
}

func (s *Score) Name() string { return "score" }

func (s *Score) ServeDNS(ctx context.Context, w dns.ResponseWriter, r *dns.Msg) (int, error) {
	if len(r.Question) == 0 {
		return plugin.NextOrFailure(s.Name(), s.Next, ctx, w, r)
	}
	req := request.Request{W: w, Req: r}

	s.mu.Lock()
	s.maybeReloadRules()
	rule := s.rules.Match(req.Name())
	if rule == nil {
		s.mu.Unlock()
		return plugin.NextOrFailure(s.Name(), s.Next, ctx, w, r)
	}
	blocked, newBucket := s.tracker.Record(rule)
	if newBucket && s.StatePath != "" && time.Since(s.lastSave) > 5*time.Second {
		s.lastSave = time.Now()
		_ = s.tracker.Save(s.StatePath)
	}
	s.mu.Unlock()

	if blocked {
		return s.writeBlock(w, r)
	}
	return plugin.NextOrFailure(s.Name(), s.Next, ctx, w, r)
}

// writeBlock answers a blocked query without consulting upstream.
func (s *Score) writeBlock(w dns.ResponseWriter, r *dns.Msg) (int, error) {
	if s.BlockMode == "zero" {
		m := new(dns.Msg)
		m.SetReply(r)
		if len(r.Question) > 0 {
			q := r.Question[0]
			hdr := dns.RR_Header{Name: q.Name, Rrtype: q.Qtype, Class: dns.ClassINET, Ttl: 60}
			switch q.Qtype {
			case dns.TypeA:
				m.Answer = []dns.RR{&dns.A{Hdr: hdr, A: []byte{0, 0, 0, 0}}}
			case dns.TypeAAAA:
				m.Answer = []dns.RR{&dns.AAAA{Hdr: hdr, AAAA: make([]byte, 16)}}
			}
		}
		if err := w.WriteMsg(m); err != nil {
			return dns.RcodeServerFailure, err
		}
		return dns.RcodeSuccess, nil
	}
	m := new(dns.Msg)
	m.SetRcode(r, dns.RcodeNameError)
	if err := w.WriteMsg(m); err != nil {
		return dns.RcodeServerFailure, err
	}
	return dns.RcodeNameError, nil
}

// maybeReloadRules reloads the rules file if it changed on disk.
// Caller must hold s.mu.
func (s *Score) maybeReloadRules() {
	if s.RulesPath == "" {
		return
	}
	fi, err := os.Stat(s.RulesPath)
	if err != nil {
		return
	}
	if fi.ModTime().Equal(s.rulesMtime) {
		return
	}
	if rules, err := LoadRules(s.RulesPath); err == nil {
		s.rules = rules
		s.rulesMtime = fi.ModTime()
	}
}

// snapshot returns the current scoreboard under lock.
func (s *Score) snapshot() (string, int, []DomainReport) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.maybeReloadRules()
	return s.tracker.Report(s.rules)
}
