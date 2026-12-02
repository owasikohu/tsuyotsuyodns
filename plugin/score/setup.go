package score

import (
	"fmt"
	"os"
	"time"

	"github.com/coredns/caddy"
	"github.com/coredns/coredns/core/dnsserver"
	"github.com/coredns/coredns/plugin"
)

func init() { plugin.Register("score", setup) }

func setup(c *caddy.Controller) error {
	s, err := parse(c)
	if err != nil {
		return plugin.Error("score", err)
	}
	dnsserver.GetConfig(c).AddPlugin(func(next plugin.Handler) plugin.Handler {
		s.Next = next
		return s
	})
	c.OnStartup(func() error {
		if s.HTTPAddr != "" {
			go func() { _ = s.serveHTTP() }()
		}
		return nil
	})
	c.OnFinalShutdown(func() error {
		if s.StatePath != "" {
			s.mu.Lock()
			defer s.mu.Unlock()
			return s.tracker.Save(s.StatePath)
		}
		return nil
	})
	return nil
}

func parse(c *caddy.Controller) (*Score, error) {
	s := &Score{BlockMode: "nxdomain", Timezone: "Asia/Tokyo"}
	for c.Next() {
		for c.NextBlock() {
			opt := c.Val()
			switch opt {
			case "rules", "state", "http", "block", "timezone":
				if !c.NextArg() {
					return nil, c.ArgErr()
				}
			default:
				return nil, fmt.Errorf("unknown option %q", opt)
			}
			switch opt {
			case "rules":
				s.RulesPath = c.Val()
			case "state":
				s.StatePath = c.Val()
			case "http":
				s.HTTPAddr = c.Val()
			case "block":
				s.BlockMode = c.Val()
			case "timezone":
				s.Timezone = c.Val()
			}
		}
	}
	if s.BlockMode != "nxdomain" && s.BlockMode != "zero" {
		return nil, fmt.Errorf("block must be nxdomain or zero, got %q", s.BlockMode)
	}
	if s.RulesPath == "" {
		return nil, fmt.Errorf("rules file is required")
	}
	rules, err := LoadRules(s.RulesPath)
	if err != nil {
		return nil, err
	}
	s.rules = rules
	if fi, err := os.Stat(s.RulesPath); err == nil {
		s.rulesMtime = fi.ModTime()
	}
	loc, err := time.LoadLocation(s.Timezone)
	if err != nil {
		return nil, fmt.Errorf("timezone: %w", err)
	}
	s.tracker = NewTracker(loc)
	if s.StatePath != "" {
		if err := s.tracker.Load(s.StatePath); err != nil && !os.IsNotExist(err) {
			return nil, fmt.Errorf("load state: %w", err)
		}
	}
	return s, nil
}
