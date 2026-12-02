package score

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"time"
)

// serveHTTP starts the dashboard + JSON API. Endpoints:
//
//	GET  /            today's scoreboard as a small HTML page
//	GET  /api/score   today's scoreboard as JSON
//	POST /api/unlock?domain=youtube.com&minutes=10   temporary unlock
func (s *Score) serveHTTP() error {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		date, total, domains := s.snapshot()
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprintf(w, "<!doctype html><meta charset=utf-8><title>tsuyotsuyodns</title>")
		fmt.Fprintf(w, "<h1>%s のスコア: %d</h1><table border=1 cellspacing=0 cellpadding=4>", date, total)
		fmt.Fprintf(w, "<tr><th>domain</th><th>minutes</th><th>score/min</th><th>score</th><th>budget</th><th>blocked</th><th>unlocked</th></tr>")
		for _, d := range domains {
			fmt.Fprintf(w, "<tr><td>%s</td><td>%d</td><td>%+d</td><td>%+d</td><td>%d</td><td>%d</td><td>%v</td></tr>",
				d.Domain, d.MinutesUsed, d.ScorePerMin, d.Score, d.BudgetMin, d.Blocked, d.Unlocked)
		}
		fmt.Fprintf(w, "</table>")
	})
	mux.HandleFunc("/api/score", func(w http.ResponseWriter, r *http.Request) {
		date, total, domains := s.snapshot()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"date": date, "total_score": total, "domains": domains,
		})
	})
	mux.HandleFunc("/api/unlock", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", http.StatusMethodNotAllowed)
			return
		}
		domain := r.URL.Query().Get("domain")
		minutes, _ := strconv.Atoi(r.URL.Query().Get("minutes"))
		if domain == "" || minutes <= 0 {
			http.Error(w, "domain and minutes are required", http.StatusBadRequest)
			return
		}
		s.mu.Lock()
		rule := s.rules.Match(domain)
		if rule == nil {
			s.mu.Unlock()
			http.Error(w, "no rule matches domain", http.StatusNotFound)
			return
		}
		s.tracker.Unlock(rule.Domain, time.Duration(minutes)*time.Minute)
		s.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"unlocked": rule.Domain, "minutes": minutes})
	})
	return http.ListenAndServe(s.HTTPAddr, mux)
}
