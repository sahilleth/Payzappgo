package httpx

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"
	"unicode/utf8"
)

func WriteJSON(w http.ResponseWriter, r *http.Request, status int, v any) {
	if status == 204 || status == 304 {
		w.WriteHeader(status)
		return
	}
	b, err := json.Marshal(v)
	if err != nil {
		WriteError(w, r, &Error{Internal, err})
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if r.Method != "HEAD" {
		_, _ = w.Write(append(b, '\n'))
	}
}

func readBody(w http.ResponseWriter, r *http.Request, max int64) ([]byte, error) {
	if r.ContentLength > max {
		return nil, &Error{Large, nil}
	}
	if r.Body == nil || r.Body == http.NoBody {
		return nil, nil
	}
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, max))
	var over *http.MaxBytesError
	if errors.As(err, &over) {
		return nil, &Error{Large, err}
	}
	if err != nil {
		return nil, &Error{Invalid, err}
	}
	return b, nil
}

// DecodeJSON accepts one JSON object. Callers should use typed integer fields for money.
func DecodeJSON(w http.ResponseWriter, r *http.Request, dst any, max int64) error {
	typ, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || typ != "application/json" || len(r.Header.Values("Content-Type")) != 1 ||
		(params["charset"] != "" && !strings.EqualFold(params["charset"], "utf-8")) {
		return &Error{Media, err}
	}
	b, err := readBody(w, r, max)
	if err != nil {
		return err
	}
	b = bytes.Trim(b, " \t\r\n")
	if len(b) == 0 || b[0] != '{' || !utf8.Valid(b) {
		return &Error{Invalid, nil}
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	d.UseNumber()
	if err = d.Decode(dst); err != nil {
		return &Error{Invalid, err}
	}
	if _, err = d.Token(); err != io.EOF {
		return &Error{Invalid, err}
	}
	return nil
}
