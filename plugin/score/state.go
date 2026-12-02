package score

import (
	"encoding/json"
	"os"
	"sort"
	"time"
)

// domainState tracks one rule domain for one day.
// Minutes holds the set of minute buckets (unix minutes) in which the
// domain was queried at least once: presence in a bucket = 1 minute used.
type domainState struct {
	Minutes map[int64]bool `json:"minutes"`
	Blocked int            `json:"blocked"`
	Queries int            `json:"queries"`
}

type stateFile struct {
	Date    string                  `json:"date"` // YYYY-MM-DD in configured timezone
	Domains map[string]*domainState `json:"domains"`
}

// Tracker holds today's usage, score and unlocks. Not goroutine-safe;
// the plugin serializes access with its mutex.
type Tracker struct {
	loc     *time.Location
	date    string
	domains map[string]*domainState
	unlocks map[string]time.Time // rule domain -> unlocked until
	now     func() time.Time     // injectable for tests
}

func NewTracker(loc *time.Location) *Tracker {
	t := &Tracker{loc: loc, domains: map[string]*domainState{}, unlocks: map[string]time.Time{}, now: time.Now}
	t.rollDay()
	return t
}

func (t *Tracker) today() string {
	return t.now().In(t.loc).Format("2006-01-02")
}

// rollDay resets all counters when the calendar day (in loc) changes.
func (t *Tracker) rollDay() {
	d := t.today()
	if d != t.date {
		t.date = d
		t.domains = map[string]*domainState{}
		t.unlocks = map[string]time.Time{}
	}
}

func (t *Tracker) domain(name string) *domainState {
	ds, ok := t.domains[name]
	if !ok {
		ds = &domainState{Minutes: map[int64]bool{}}
		t.domains[name] = ds
	}
	return ds
}

// Record registers a query for the rule domain in the current minute
// bucket. It reports whether this query should be blocked: true when a
// budget exists, is already exhausted by earlier minutes, and the domain
// is not temporarily unlocked.
func (t *Tracker) Record(rule *Rule) (blocked bool, newBucket bool) {
	t.rollDay()
	ds := t.domain(rule.Domain)
	ds.Queries++
	if until, ok := t.unlocks[rule.Domain]; ok && t.now().Before(until) {
		_, newBucket = t.addBucket(ds)
		return false, newBucket
	}
	if rule.BudgetMin > 0 && len(ds.Minutes) >= rule.BudgetMin {
		if _, seen := ds.Minutes[t.minute()]; !seen {
			ds.Blocked++
			return true, false
		}
	}
	_, newBucket = t.addBucket(ds)
	return false, newBucket
}

func (t *Tracker) minute() int64 {
	return t.now().Unix() / 60
}

func (t *Tracker) addBucket(ds *domainState) (int, bool) {
	m := t.minute()
	if ds.Minutes[m] {
		return len(ds.Minutes), false
	}
	ds.Minutes[m] = true
	return len(ds.Minutes), true
}

// Unlock allows a rule domain until now+d, regardless of budget.
func (t *Tracker) Unlock(domain string, d time.Duration) {
	t.rollDay()
	t.unlocks[domain] = t.now().Add(d)
}

// DomainReport is a snapshot of one rule domain for display/API.
type DomainReport struct {
	Domain      string `json:"domain"`
	MinutesUsed int    `json:"minutes_used"`
	ScorePerMin int    `json:"score_per_min"`
	Score       int    `json:"score"`
	BudgetMin   int    `json:"budget_min"`
	Blocked     int    `json:"blocked"`
	Queries     int    `json:"queries"`
	Unlocked    bool   `json:"unlocked"`
}

// Report builds the full scoreboard for the given rules.
func (t *Tracker) Report(rules *Rules) (date string, total int, domains []DomainReport) {
	t.rollDay()
	for _, rule := range rules.List {
		rep := DomainReport{Domain: rule.Domain, ScorePerMin: rule.ScorePerMin, BudgetMin: rule.BudgetMin}
		if ds, ok := t.domains[rule.Domain]; ok {
			rep.MinutesUsed = len(ds.Minutes)
			rep.Blocked = ds.Blocked
			rep.Queries = ds.Queries
		}
		rep.Score = rep.MinutesUsed * rep.ScorePerMin
		if until, ok := t.unlocks[rule.Domain]; ok && t.now().Before(until) {
			rep.Unlocked = true
		}
		total += rep.Score
		domains = append(domains, rep)
	}
	sort.Slice(domains, func(i, j int) bool { return domains[i].Domain < domains[j].Domain })
	return t.date, total, domains
}

// Save persists today's state as JSON.
func (t *Tracker) Save(path string) error {
	t.rollDay()
	sf := stateFile{Date: t.date, Domains: t.domains}
	b, err := json.MarshalIndent(sf, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o644)
}

// Load restores state saved by Save, if it belongs to today.
func (t *Tracker) Load(path string) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var sf stateFile
	if err := json.Unmarshal(b, &sf); err != nil {
		return err
	}
	t.rollDay()
	if sf.Date != t.date {
		return nil // stale file from a previous day: start fresh
	}
	for name, ds := range sf.Domains {
		if ds.Minutes == nil {
			ds.Minutes = map[int64]bool{}
		}
		t.domains[name] = ds
	}
	return nil
}
