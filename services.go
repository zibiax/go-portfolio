package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Service is one thing hosted on a subdomain of evenbom.se, shown on the
// front page. Only list services meant to be public: everything here is
// advertised on the page and checked from the outside.
type Service struct {
	Subdomain string // "" for the root domain
	Name      string
	Summary   string
	Stack     string
	Repo      string // GitHub repository name, links the service to its project row
	Container string // Docker container name on the Pi, for "running for" via Prometheus
}

func (s Service) Host() string {
	if s.Subdomain == "" {
		return rootDomain
	}
	return s.Subdomain + "." + rootDomain
}

func (s Service) URL() string { return "https://" + s.Host() + "/" }

const rootDomain = "evenbom.se"

var services = []Service{
	{
		Subdomain: "hinna",
		Name:      "Hinna",
		Summary:   "Departures near you in Sweden and Norway, live vehicles on the map, and which part of the platform to stand on.",
		Stack:     "Android app in Kotlin, with a Go backend",
		Repo:      "hinna",
		Container: "hinna-backend",
	},
	{
		Subdomain: "archreg",
		Name:      "Archreg",
		Summary:   "Checks a building design against the detaljplan for its site and Boverket's building rules, right in the browser.",
		Stack:     "WebAssembly in the browser, served by Go",
		Repo:      "archreg",
		Container: "archreg-archreg-1",
	},
	{
		Subdomain: "ai-prices",
		Name:      "Should I buy now?",
		Summary:   "Tracks Swedish prices for RAM, SSDs, hard drives and graphics cards twice a day, and shows whether they're trending down.",
		Stack:     "Go and SQLite, with uPlot charts",
		Repo:      "ai-prices",
		Container: "ai-prices",
	},
	{
		Subdomain: "",
		Name:      "This site",
		Summary:   "My projects, a blog, and the live status on this page.",
		Stack:     "Go and Svelte",
		Repo:      "go-portfolio",
		Container: "go-portfolio-portfolio-1",
	},
}

// ServiceStatus is what /status reports for one service.
type ServiceStatus struct {
	Host      string `json:"host"`
	Up        bool   `json:"up"`
	LatencyMs int64  `json:"latencyMs,omitempty"`
	// StartedAt is when the container last started (deploy or reboot), if
	// Prometheus is configured and knows the container.
	StartedAt *time.Time `json:"startedAt,omitempty"`
}

// MachineStatus describes the Raspberry Pi, read from Prometheus
// (node-exporter + cAdvisor). Fields are omitted when unavailable.
type MachineStatus struct {
	UptimeSeconds *float64 `json:"uptimeSeconds,omitempty"`
	Containers    *int     `json:"containers,omitempty"`
	TempC         *float64 `json:"tempC,omitempty"`
	CPUPercent    *float64 `json:"cpuPercent,omitempty"`
}

type StatusReport struct {
	CheckedAt time.Time       `json:"checkedAt"`
	Services  []ServiceStatus `json:"services"`
	Machine   *MachineStatus  `json:"machine,omitempty"`
}

// The status is rebuilt at most once per statusTTL however many visitors ask,
// so the page can't be used to hammer the services or Prometheus.
const statusTTL = 60 * time.Second

var (
	statusMu     sync.Mutex
	statusCache  StatusReport
	statusCached time.Time
	statusClient = &http.Client{
		Timeout: 6 * time.Second,
		// A redirect still means the service answered.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
)

func handleStatus(w http.ResponseWriter, r *http.Request) {
	statusMu.Lock()
	if time.Since(statusCached) > statusTTL {
		statusCache = buildStatus(r.Context())
		statusCached = time.Now()
	}
	report := statusCache
	statusMu.Unlock()

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "public, max-age=30")
	json.NewEncoder(w).Encode(report)
}

func buildStatus(parent context.Context) StatusReport {
	// Not tied to the visitor's request: a client hanging up shouldn't leave
	// a half-built report in the cache for the next minute.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(parent), 8*time.Second)
	defer cancel()

	report := StatusReport{CheckedAt: time.Now().UTC(), Services: make([]ServiceStatus, len(services))}

	var wg sync.WaitGroup
	for i, s := range services {
		wg.Add(1)
		go func() {
			defer wg.Done()
			report.Services[i] = checkService(ctx, s)
		}()
	}

	var started map[string]time.Time
	var machine *MachineStatus
	if prom := os.Getenv("PROMETHEUS_URL"); prom != "" {
		wg.Add(1)
		go func() {
			defer wg.Done()
			started, machine = queryPrometheus(ctx, prom)
		}()
	}
	wg.Wait()

	for i, s := range services {
		if t, ok := started[s.Container]; ok {
			report.Services[i].StartedAt = &t
		}
	}
	report.Machine = machine
	return report
}

func checkService(ctx context.Context, s Service) ServiceStatus {
	status := ServiceStatus{Host: s.Host()}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.URL(), nil)
	if err != nil {
		return status
	}
	req.Header.Set("User-Agent", "evenbom.se status check")

	start := time.Now()
	resp, err := statusClient.Do(req)
	if err != nil {
		log.Printf("status check %s: %v", s.Host(), err)
		return status
	}
	resp.Body.Close()

	// 5xx (including Cloudflare's 502/530 when the origin is down) is "down".
	status.Up = resp.StatusCode < 500
	if status.Up {
		status.LatencyMs = time.Since(start).Milliseconds()
	}
	return status
}

// queryPrometheus reads container start times and a few host readings. Any
// query that fails is simply left out of the result.
func queryPrometheus(ctx context.Context, base string) (map[string]time.Time, *MachineStatus) {
	names := make([]string, 0, len(services))
	for _, s := range services {
		if s.Container != "" {
			names = append(names, s.Container)
		}
	}

	started := map[string]time.Time{}
	if len(names) > 0 {
		q := fmt.Sprintf(`container_start_time_seconds{name=~%q}`, strings.Join(names, "|"))
		for _, v := range promQuery(ctx, base, q) {
			if v.value > 0 {
				started[v.labels["name"]] = time.Unix(int64(v.value), 0).UTC()
			}
		}
	}

	m := &MachineStatus{}
	if v := promScalar(ctx, base, `time() - node_boot_time_seconds`); v != nil {
		m.UptimeSeconds = v
	}
	if v := promScalar(ctx, base, `count(container_last_seen{name!=""})`); v != nil {
		n := int(*v)
		m.Containers = &n
	}
	if v := promScalar(ctx, base, `max(node_thermal_zone_temp{type="cpu-thermal"})`); v != nil {
		m.TempC = v
	}
	if v := promScalar(ctx, base, `100 * (1 - avg(rate(node_cpu_seconds_total{mode="idle"}[5m])))`); v != nil {
		m.CPUPercent = v
	}
	if m.UptimeSeconds == nil && m.Containers == nil && m.TempC == nil && m.CPUPercent == nil {
		m = nil
	}
	return started, m
}

type promSample struct {
	labels map[string]string
	value  float64
}

func promQuery(ctx context.Context, base, query string) []promSample {
	u := strings.TrimRight(base, "/") + "/api/v1/query?query=" + url.QueryEscape(query)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		log.Printf("prometheus: %v", err)
		return nil
	}
	defer resp.Body.Close()

	var body struct {
		Status string `json:"status"`
		Data   struct {
			Result []struct {
				Metric map[string]string `json:"metric"`
				Value  [2]any            `json:"value"`
			} `json:"result"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil || body.Status != "success" {
		log.Printf("prometheus %q: bad response (%v)", query, err)
		return nil
	}

	out := make([]promSample, 0, len(body.Data.Result))
	for _, r := range body.Data.Result {
		s, _ := r.Value[1].(string)
		f, err := strconv.ParseFloat(s, 64)
		if err != nil {
			continue
		}
		out = append(out, promSample{labels: r.Metric, value: f})
	}
	return out
}

func promScalar(ctx context.Context, base, query string) *float64 {
	res := promQuery(ctx, base, query)
	if len(res) == 0 {
		return nil
	}
	v := res[0].value
	return &v
}
