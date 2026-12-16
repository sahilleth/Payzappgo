package httpx

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/sahilleth/Payzappgo/internal/platform/config"
	"github.com/sahilleth/Payzappgo/internal/platform/logging"
)

func TestIDs(t *testing.T) {
	for _, in := range []string{"", "valid_1-2", "bad\r\n", "a b", "é", strings.Repeat("x", 65), "duplicate"} {
		req := httptest.NewRequest("GET", "/", nil)
		req.Header.Set(RequestIDHeader, in)
		if in == "duplicate" {
			req.Header.Add(RequestIDHeader, "second")
		}
		w := httptest.NewRecorder()
		RequestID(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			id := RequestIDFrom(r.Context())
			if w.Header().Get(RequestIDHeader) != id || id == "" {
				t.Fatal("propagation")
			}
			if in == "valid_1-2" {
				if in != id {
					t.Fatal(id)
				}
			} else if uuid.Validate(id) != nil {
				t.Fatal(id)
			}
		})).ServeHTTP(w, req)
	}
	if RequestIDFrom(t.Context()) != "" {
		t.Fatal("leaked id")
	}
}
func TestConcurrentIDs(t *testing.T) {
	var wg sync.WaitGroup
	var ids sync.Map
	h := RequestID(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := RequestIDFrom(r.Context())
		if _, seen := ids.LoadOrStore(id, true); seen || id != w.Header().Get(RequestIDHeader) {
			t.Error("id collision")
		}
	}))
	for range 64 {
		wg.Go(func() { h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil)) })
	}
	wg.Wait()
}

func invoke(h http.Handler, w http.ResponseWriter, r *http.Request) (abort any) {
	defer func() { abort = recover() }()
	h.ServeHTTP(w, r)
	return nil
}
func TestStack(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
		abort  bool
	}{
		{"empty", 200, "", false}, {"implicit", 200, "abc", false}, {"explicit", 201, "xy", false},
		{"panic", 500, "", false}, {"partial", 202, "xy", true}, {"abort", 499, "", true}, {"flush", 200, "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var b bytes.Buffer
			log := logging.New(&b, "svc", "test", slog.LevelInfo, "json")
			h := Stack(config.Config{Request: time.Second, MaxBody: 100}, log, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if RequestIDFrom(r.Context()) != "abc" || w.Header().Get("Cache-Control") != "no-store" {
					t.Fatal("order")
				}
				r.Pattern = "/items/{id}"
				switch tc.name {
				case "implicit":
					io.WriteString(w, "abc")
				case "explicit":
					w.WriteHeader(201)
					w.WriteHeader(403)
					io.WriteString(w, "xy")
				case "panic":
					panic("PRIVATE")
				case "partial":
					w.WriteHeader(202)
					io.WriteString(w, "xy")
					panic("PRIVATE")
				case "flush":
					if http.NewResponseController(w).Flush() != nil {
						t.Error("flush")
					}
					panic("PRIVATE")
				case "abort":
					panic(http.ErrAbortHandler)
				}
			}))
			r := httptest.NewRequest("POST", "/items/PRIVATE?q=PRIVATE", strings.NewReader("PRIVATE"))
			r.Header.Set(RequestIDHeader, "abc")
			for _, key := range []string{"Authorization", "Cookie", "X-Forwarded-For"} {
				r.Header.Set(key, "PRIVATE")
			}
			w := httptest.NewRecorder()
			abort := invoke(h, w, r)
			if (abort == http.ErrAbortHandler) != tc.abort || abort != nil && !tc.abort {
				t.Fatal(abort)
			}
			if strings.Contains(b.String()+w.Body.String(), "PRIVATE") {
				t.Fatal("leak")
			}
			if tc.name == "panic" {
				if w.Code != 500 || !strings.Contains(w.Body.String(), `"request_id":"abc"`) || !strings.Contains(w.Body.String(), "INTERNAL_ERROR") {
					t.Fatal(w.Body.String())
				}
			} else if w.Body.String() != tc.body {
				t.Fatal(w.Body.String())
			}
			if w.Header().Get("X-Content-Type-Options") != "nosniff" || w.Header().Get("X-Frame-Options") != "DENY" || w.Header().Get("Referrer-Policy") != "no-referrer" || w.Header().Get("Strict-Transport-Security") != "" || w.Header().Get("Access-Control-Allow-Origin") != "" {
				t.Fatal("headers")
			}
			lines := strings.Split(strings.TrimSpace(b.String()), "\n")
			var event struct {
				Status, Bytes int
				Method, Route string
				ID            string `json:"request_id"`
				Duration      int64
			}
			if json.Unmarshal([]byte(lines[len(lines)-1]), &event) != nil || event.ID != "abc" || event.Status != tc.status || event.Bytes != w.Body.Len() || event.Method != "POST" || event.Route != "/items/{id}" || event.Duration <= 0 {
				t.Fatal(b.String())
			}
		})
	}
}
func TestDeadline(t *testing.T) {
	for _, cancelRequest := range []bool{true, false} {
		ctx, cancel := context.WithCancel(t.Context())
		r := httptest.NewRequestWithContext(ctx, "GET", "/", nil)
		w := httptest.NewRecorder()
		d := time.Second
		if !cancelRequest {
			d = 5 * time.Millisecond
		}
		h := Deadline(d, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if _, ok := r.Context().Deadline(); !ok {
				t.Error("no deadline")
			}
			if cancelRequest {
				cancel()
			}
			<-r.Context().Done()
			w.WriteHeader(201)
			if _, e := io.WriteString(w, "late"); e == nil {
				t.Error("late write")
			}
		}))
		abort := invoke(h, w, r)
		cancel()
		if cancelRequest {
			if abort != http.ErrAbortHandler || w.Body.Len() != 0 {
				t.Fatal("cancellation")
			}
		} else if abort != nil || w.Code != 504 || !strings.Contains(w.Body.String(), "REQUEST_TIMEOUT") {
			t.Fatal(w.Code, abort)
		}
	}
}
func TestLimits(t *testing.T) {
	for _, unknown := range []bool{true, false} {
		for n := 0; n <= 5; n++ {
			r := httptest.NewRequest("POST", "/", strings.NewReader(strings.Repeat("x", n)))
			if unknown {
				r.ContentLength = -1
				r.TransferEncoding = []string{"chunked"}
			}
			w := httptest.NewRecorder()
			Limit(4, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				b, _ := io.ReadAll(r.Body)
				if len(b) != n {
					t.Fatal("body")
				}
				w.WriteHeader(204)
			})).ServeHTTP(w, r)
			if n > 4 && w.Code != 413 || n <= 4 && w.Code != 204 {
				t.Fatal(n, w.Code)
			}
		}
	}
}
func TestJSON(t *testing.T) {
	for _, tc := range []struct {
		body, media string
		status      int
	}{
		{`{"amount":9223372036854775807}`, "application/json; charset=utf-8", 200},
		{`{"amount":1.5}`, "application/json", 400},
		{"", "application/json", 400}, {"null", "application/json", 400},
		{"{", "application/json", 400}, {`{"PRIVATE":1}`, "application/json", 400},
		{"{} {}", "application/json", 400}, {"{} junk", "application/json", 400},
		{"{}", "text/plain", 415}, {"{}", "", 415}, {strings.Repeat("x", 100), "application/json", 413},
	} {
		r := httptest.NewRequest("POST", "/", strings.NewReader(tc.body))
		r.Header.Set("Content-Type", tc.media)
		w := httptest.NewRecorder()
		var dst struct {
			Amount int64 `json:"amount"`
		}
		if err := DecodeJSON(w, r, &dst, 64); err != nil {
			WriteError(w, r, err)
		} else {
			WriteJSON(w, r, 200, dst)
		}
		if w.Code != tc.status || w.Header().Get("Content-Type") != "application/json" || strings.Contains(w.Body.String(), "PRIVATE") {
			t.Fatal(tc, w.Code)
		}
	}
}
func TestErrors(t *testing.T) {
	for kind, p := range catalog {
		r := httptest.NewRequest("GET", "/", nil)
		w := httptest.NewRecorder()
		WriteError(w, r, fmt.Errorf("PRIVATE: %w", &Error{kind, errors.New("PRIVATE")}))
		if w.Code != p.status || !strings.Contains(w.Body.String(), string(kind)) || strings.Contains(w.Body.String(), "PRIVATE") {
			t.Fatal(kind)
		}
	}
	w := httptest.NewRecorder()
	WriteJSON(w, httptest.NewRequest("GET", "/", nil), 200, make(chan int))
	if w.Code != 500 {
		t.Fatal("unencodable response")
	}
}

func TestValidationDetailsAndNumbers(t *testing.T) {
	for _, field := range []InvalidField{"amount", "PRIVATE"} {
		w := httptest.NewRecorder()
		WriteError(w, httptest.NewRequest("GET", "/", nil), &Error{Validation, field})
		if strings.Contains(w.Body.String(), "PRIVATE") || strings.Contains(w.Body.String(), "fields") != (field == "amount") {
			t.Fatal(w.Body.String())
		}
	}
	r := httptest.NewRequest("POST", "/", strings.NewReader(`{"amount":9007199254740993}`))
	r.Header.Set("Content-Type", "application/json")
	var values map[string]any
	if err := DecodeJSON(httptest.NewRecorder(), r, &values, 128); err != nil || values["amount"] != json.Number("9007199254740993") {
		t.Fatal(err)
	}
}

func TestConcurrentAccess(t *testing.T) {
	var logs bytes.Buffer
	log := logging.New(&logs, "test", "test", slog.LevelInfo, "json")
	h := Stack(config.Config{Request: time.Second, MaxBody: 1024}, log, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Pattern = "/known"
		io.WriteString(w, RequestIDFrom(r.Context()))
	}))
	var wg sync.WaitGroup
	for i := range 32 {
		wg.Go(func() {
			id := fmt.Sprintf("id-%d", i)
			r := httptest.NewRequest("GET", "/known", nil)
			r.Header.Set(RequestIDHeader, id)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Body.String() != id || w.Header().Get(RequestIDHeader) != id {
				t.Error("wrong request")
			}
		})
	}
	wg.Wait()
	ids := map[string]bool{}
	for _, line := range bytes.Split(bytes.TrimSpace(logs.Bytes()), []byte("\n")) {
		var event struct {
			ID string `json:"request_id"`
		}
		if json.Unmarshal(line, &event) != nil || event.ID == "" {
			t.Fatal("invalid log")
		}
		ids[event.ID] = true
	}
	if len(ids) != 32 {
		t.Fatal(len(ids))
	}
}

func TestMutationDeadline(t *testing.T) {
	w := httptest.NewRecorder()
	Deadline(10*time.Millisecond, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		MarkMutation(w)
		<-r.Context().Done()
		WriteJSON(w, r, 201, "late")
	})).ServeHTTP(w, httptest.NewRequest("POST", "/", nil))
	if w.Code != 500 || !strings.Contains(w.Body.String(), "COMMIT_UNKNOWN") || strings.Contains(w.Body.String(), "late") {
		t.Fatal(w.Body.String())
	}
}
