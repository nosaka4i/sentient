package web

import (
	"net/http"

	"github.com/nosaka4i/sentient/pro/internal/health"
	"github.com/nosaka4i/sentient/pro/internal/render"
	"github.com/nosaka4i/sentient/pro/internal/version"
)

// warningRows is how many warnings the dashboard lists before "more".
const warningRows = attentionRows

type warningsPage struct {
	page
	Warnings []health.Warning
	Checked  since
}

// warnings is /warnings: every warning in full, the way /alerts lists the alerts.
// The dashboard shows the first few.
func (s *Server) warnings(w http.ResponseWriter, r *http.Request) {
	rep, err := s.src.Health(r.Context())
	if err != nil {
		s.down(w, err)
		return
	}
	s.setAlert(rep)
	now := s.now()
	s.render(w, http.StatusOK, "warnings", warningsPage{
		page:     page{Title: "warnings", Version: version.Version, Refresh: RefreshSeconds, Live: true, Sub: true},
		Warnings: rep.Warnings(),
		Checked:  since{ISO: iso(rep.CheckedAt, now), Date: render.Date(rep.CheckedAt, now)},
	})
}
