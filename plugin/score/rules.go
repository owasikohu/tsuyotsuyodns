package score

import (
	"fmt"
	"os"
	"strings"

	"gopkg.in/yaml.v3"
)

// Rule is one scoring rule for a domain and its subdomains.
type Rule struct {
	Domain       string `yaml:"domain"`
	ScorePerMin  int    `yaml:"score_per_min"`
	BudgetMin    int    `yaml:"budget_min"` // 0 = unlimited
}

type rulesFile struct {
	Rules []Rule `yaml:"rules"`
}

// Rules is a loaded, normalized rule set.
type Rules struct {
	List []Rule
}

// LoadRules reads and validates a rules YAML file.
func LoadRules(path string) (*Rules, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var rf rulesFile
	if err := yaml.Unmarshal(b, &rf); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	r := &Rules{}
	for _, rule := range rf.Rules {
		d := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(rule.Domain), "."))
		if d == "" {
			return nil, fmt.Errorf("rule with empty domain in %s", path)
		}
		rule.Domain = d
		r.List = append(r.List, rule)
	}
	return r, nil
}

// Match returns the rule with the longest matching domain suffix, or nil.
// "www.youtube.com" matches a rule for "youtube.com".
func (r *Rules) Match(qname string) *Rule {
	q := strings.ToLower(strings.TrimSuffix(qname, "."))
	var best *Rule
	for i := range r.List {
		d := r.List[i].Domain
		if q == d || strings.HasSuffix(q, "."+d) {
			if best == nil || len(d) > len(best.Domain) {
				best = &r.List[i]
			}
		}
	}
	return best
}
