// Package web serves sentient's web UI (`sen serve`): server-rendered
// pages from the embedded templates in /web, with data from sentientd over
// the local API. It runs as the user, never inside sentientd.
package web

import (
	"context"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"time"

	"github.com/nosaka4i/sentient/pro/internal/api"
	"github.com/nosaka4i/sentient/pro/internal/health"
	"github.com/nosaka4i/sentient/pro/internal/query"
	"github.com/nosaka4i/sentient/pro/internal/render"
	"github.com/nosaka4i/sentient/pro/internal/version"
	assets "github.com/nosaka4i/sentient/pro/web"
)

// RefreshSeconds is how often the "sentientd is not reachable" page checks again.
// No other page reloads itself: it would fold away what the reader has opened.
const RefreshSeconds = 30

// Source is what the pages need from sentientd (api.Client).
type Source interface {
	Status(ctx context.Context, from, to time.Time) (*query.Status, string, error)
	Health(ctx context.Context) (*health.Report, error)
	PromptDetail(ctx context.Context, id int64) (*query.PromptDetail, error)
	ListAgents(ctx context.Context) ([]query.AgentRow, error)
	AgentDetail(ctx context.Context, id string) (*query.AgentDetail, error)
	AgentTimeline(ctx context.Context, id string, f query.TimelineFilter) (*query.Timeline, error)
	PromptWindow(ctx context.Context, req query.WindowRequest) (*query.PromptWindow, error)
	SessionDetail(ctx context.Context, sessionID string) (*query.SessionDetail, error)
	SessionList(ctx context.Context, days int) (*query.SessionList, error)
	ActivityList(ctx context.Context, req query.ActivityRequest) (*query.Activity, error)
	AlertList(ctx context.Context, f query.AlertFilter) (*query.AlertList, error)
	AlertDetail(ctx context.Context, id int64) (*query.AlertDetail, error)
	ReviewAlert(ctx context.Context, id int64, reviewed bool) error
}

// Server is the web UI.
type Server struct {
	src    Source
	socket string // shown when sentientd is unreachable
	now    func() time.Time
	home   string // the user's home, to show ~/… paths
	log    *slog.Logger
	pages  map[string]*template.Template
	static http.Handler

	siteAlert  atomic.Pointer[siteAlert] // the last look at Health, for the banner and the icon's dot
	refreshing atomic.Bool
}

// New returns a Server reading from src. socket is only used in messages.
func New(src Source, socket string, log *slog.Logger) (*Server, error) {
	if log == nil {
		log = slog.Default()
	}
	home, _ := os.UserHomeDir()
	s := &Server{src: src, socket: socket, now: time.Now, home: home, log: log, pages: map[string]*template.Template{}}
	for _, page := range []string{"activity", "agent", "agents", "alert", "alerts", "dashboard", "health", "prompt", "prompts", "session", "sessions", "warnings", "down"} {
		notice := s.notice
		if page == "down" {
			// sentientd cannot be asked: the page says so itself
			notice = func() *siteAlert { return nil }
		}
		t, err := template.New("layout.html").Funcs(template.FuncMap{"notice": notice}).
			ParseFS(assets.FS, "templates/layout.html", "templates/"+page+".html")
		if err != nil {
			return nil, fmt.Errorf("parse %s: %w", page, err)
		}
		s.pages[page] = t
	}
	static, err := fs.Sub(assets.FS, "static")
	if err != nil {
		return nil, err
	}
	if s.static, err = newStaticHandler(static); err != nil {
		return nil, err
	}
	return s, nil
}

// Handler returns the HTTP handler.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.dashboard)
	mux.HandleFunc("GET /health", s.health)
	mux.HandleFunc("GET /warnings", s.warnings)
	mux.HandleFunc("GET /prompt/{id}", s.prompt)
	mux.HandleFunc("GET /prompts", s.prompts)
	mux.HandleFunc("GET /prompts/data", s.promptsData)
	mux.HandleFunc("GET /session/{id}", s.session)
	mux.HandleFunc("GET /sessions", s.sessions)
	mux.HandleFunc("GET /agents", s.agents)
	mux.HandleFunc("GET /agent/{id}", s.agent)
	mux.HandleFunc("GET /activity", s.activity)
	mux.HandleFunc("GET /alerts", s.alerts)
	mux.HandleFunc("GET /alert/{id}", s.alert)
	mux.HandleFunc("POST /alert/{id}/review", s.review)
	mux.Handle("GET /static/", s.static)
	return localOnly(gzipped(mux))
}

// localOnly rejects requests whose Host isn't a loopback name, so a web
// page on another site can't read this one through DNS rebinding.
func localOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		host = strings.Trim(host, "[]")
		ip := net.ParseIP(host)
		if host != "localhost" && (ip == nil || !ip.IsLoopback()) {
			http.Error(w, "sen serve only answers on localhost", http.StatusForbidden)
			return
		}
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		// not "no-referrer": with that, browsers send "Origin: null" on a form POST,
		// and the review button's same-origin check would refuse the page's own form
		w.Header().Set("Referrer-Policy", "same-origin")
		next.ServeHTTP(w, r)
	})
}

// page is the data every page's layout uses.
type page struct {
	Title   string
	Version string
	Refresh int
	Live    bool
	Since   *since
	Nav     string // current header link ("dashboard", "sessions", "prompts", "health")
	Sub     bool   // a sub-page (back link, tighter top spacing)
}

type since struct{ ISO, Date, Ago string }

type dashboardPage struct {
	page
	AttentionCount                int // open alerts
	Attention                     []alertRowView
	AttentionMore                 int              // open alerts beyond the rows listed
	Warnings                      []health.Warning // the first few findings about the agents; their own card, apart from the alerts
	WarningCount                  int
	WarningsMore                  int
	OpenHigh, OpenMedium, OpenLow int64
	Tiles                         []tile
	PromptsTotal                  int64
	Prompts                       []promptView
}

type downPage struct {
	page
	Socket string
	Detail string
}

func (s *Server) dashboard(w http.ResponseWriter, r *http.Request) {
	now := s.now()
	st, _, err := s.src.Status(r.Context(), now.Add(-24*time.Hour), now)
	if err != nil {
		s.down(w, err)
		return
	}
	p := dashboardPage{
		page:         page{Title: "status", Nav: "dashboard", Version: version.Version},
		Tiles:        tiles(st.Activity),
		PromptsTotal: st.PromptsTotal,
	}
	if !st.HistoryBegins.IsZero() {
		p.Since = &since{
			ISO:  st.HistoryBegins.In(now.Location()).Format("2006-01-02T15:04"),
			Date: render.Date(st.HistoryBegins, now),
			Ago:  render.Ago(st.HistoryBegins, now),
		}
	}
	for _, pr := range st.Prompts {
		p.Prompts = append(p.Prompts, newPromptView(pr, now))
	}
	al, err := s.src.AlertList(r.Context(), query.AlertFilter{Status: query.AlertOpen, Limit: attentionRows})
	if err != nil {
		s.down(w, err)
		return
	}
	if al != nil {
		p.AttentionCount = int(al.Counts.Open)
		p.OpenHigh, p.OpenMedium, p.OpenLow = al.Counts.OpenHigh, al.Counts.OpenMedium, al.Counts.OpenLow
		for _, a := range al.Alerts {
			p.Attention = append(p.Attention, newAlertRow(a, now, s.home))
		}
		p.AttentionMore = max(p.AttentionCount-len(p.Attention), 0)
	}
	// Warnings are sentient's own state, not agent activity: when Health cannot
	// answer the dashboard still shows the alerts.
	if rep, err := s.src.Health(r.Context()); err == nil && rep != nil {
		s.setAlert(rep)
		all := rep.Warnings()
		p.WarningCount = len(all)
		p.Warnings = all[:min(len(all), warningRows)]
		p.WarningsMore = len(all) - len(p.Warnings)
	}
	s.render(w, http.StatusOK, "dashboard", p)
}

// down renders the "sentientd is not reachable" page (503) for any error
// getting data; the detail is shown unless it's plain unreachability.
func (s *Server) down(w http.ResponseWriter, err error) {
	p := downPage{
		page:   page{Title: "sentientd unreachable", Version: version.Version, Refresh: RefreshSeconds},
		Socket: s.socket,
	}
	if !errors.Is(err, api.ErrUnreachable) {
		p.Detail = err.Error()
		s.log.Error("status from sentientd", "err", err)
	}
	s.render(w, http.StatusServiceUnavailable, "down", p)
}

func (s *Server) render(w http.ResponseWriter, code int, name string, data any) {
	var b strings.Builder
	if err := s.pages[name].ExecuteTemplate(&b, "layout", data); err != nil {
		s.log.Error("render page", "page", name, "err", err)
		http.Error(w, "internal error rendering page", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_, _ = w.Write([]byte(b.String()))
}

// ActivityHref links a tile to its activity list.
func ActivityHref(resource, action string) string {
	return "/activity?" + url.Values{"resource": {resource}, "action": {action}}.Encode()
}
