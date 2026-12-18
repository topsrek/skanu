package workflow

import (
	"crypto/subtle"
	"net/http"
	"strings"

	"skanu/app/internal/core"
)

// requestActor determines the acting party and optional confirmation from the
// server's internal header. Only requests carrying the matching InternalSecret
// in X-Skanu-Internal may set X-Skanu-Actor or X-Skanu-Confirmed-By; every
// other request is treated as the human user.
func (s *Service) requestActor(r *http.Request) (actor, confirmedBy string) {
	sec := s.deps.InternalSecret
	if sec != "" && subtle.ConstantTimeCompare([]byte(r.Header.Get(core.HeaderInternal)), []byte(sec)) == 1 {
		actor = strings.TrimSpace(r.Header.Get(core.HeaderActor))
		if actor == "" {
			actor = "system"
		}
		confirmedBy = strings.TrimSpace(r.Header.Get(core.HeaderConfirmedBy))
		return actor, confirmedBy
	}
	return core.UserActor, ""
}
