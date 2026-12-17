package auth

import (
	"net/http"
	"sync"
	"time"

	"github.com/sahilleth/Payzappgo/internal/platform/authn"
	x "github.com/sahilleth/Payzappgo/internal/platform/httpx"
)

// A single process-local budget keeps memory fixed even with arbitrary email inputs.
type loginBudget struct {
	mu    sync.Mutex
	until time.Time
	used  int
}

func (b *loginBudget) allow(now time.Time) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !now.Before(b.until) {
		b.until = now.Add(30 * time.Second)
		b.used = 0
	}
	if b.used >= 20 {
		return false
	}
	b.used++
	return true
}

func Handler(s *Service, v authn.Verifier, probes http.Handler) http.Handler {
	var budget loginBudget
	mux := http.NewServeMux()
	mux.Handle("/", probes)
	for _, name := range []string{"register", "login", "refresh", "logout", "logout-all", "me"} {
		var h http.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := r.Context()
			method := "POST"
			if name == "me" {
				method = "GET"
			}
			if r.Method != method {
				w.Header().Set("Allow", method)
				x.WriteError(w, r, problem(x.Method))
				return
			}
			if r.URL.RawQuery != "" {
				x.WriteError(w, r, problem(x.Invalid))
				return
			}
			var body any
			var err error
			status := 200
			p, _ := authn.From(ctx)
			switch name {
			case "register", "login":
				var in struct {
					Email    string `json:"email"`
					Password string `json:"password"`
				}
				if err = x.DecodeJSON(w, r, &in, 8192); err != nil {
					break
				}
				if name == "login" && !budget.allow(time.Now()) {
					err = problem(x.Limited)
					break
				}
				x.MarkMutation(w)
				if name == "register" {
					status = 201
					body, err = s.Register(ctx, in.Email, in.Password)
				} else {
					body, err = s.Login(ctx, in.Email, in.Password)
				}
			case "refresh":
				var in struct {
					Refresh string `json:"refresh_token"`
				}
				if err = x.DecodeJSON(w, r, &in, 8192); err != nil {
					break
				}
				x.MarkMutation(w)
				body, err = s.Refresh(ctx, in.Refresh)
			case "me":
				body, err = s.Me(ctx, p)
			default:
				if r.ContentLength != 0 {
					err = problem(x.Invalid)
					break
				}
				x.MarkMutation(w)
				status = 204
				err = s.Logout(ctx, p, name == "logout-all")
			}
			if err != nil {
				x.WriteError(w, r, err)
				return
			}
			x.WriteJSON(w, r, status, body)
		})
		if name == "me" || name == "logout" || name == "logout-all" {
			h = v.Require(h)
		}
		mux.Handle("/v1/auth/"+name, h)
	}
	return mux
}
