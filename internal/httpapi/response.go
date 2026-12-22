// Package httpapi implements the extension's shared HTTP response conventions.
package httpapi

import (
	"encoding/json"
	"github.com/prusa3d/prusa-connect/sdk/routesapi"
	"io"
	"net/http"
)

func RequirePrincipal(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if routesapi.PrincipalOf(r) == "" {
			Problem(w, http.StatusForbidden, "Sign-in is required.")
			return
		}
		next(w, r)
	}
}

func JSONResponse(w http.ResponseWriter, body any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(body)
}

func DecodeJSON(w http.ResponseWriter, r *http.Request, limit int64, dst any) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	decoder.DisallowUnknownFields()
	return decoder.Decode(dst) == nil && decoder.Decode(new(any)) == io.EOF
}

func Problem(w http.ResponseWriter, status int, detail string) {
	CodedProblem(w, status, "REQUEST_FAILED", detail)
}

func CodedProblem(w http.ResponseWriter, status int, code, detail string) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"type": "about:blank", "title": http.StatusText(status), "status": status,
		"detail": detail, "code": "spoolman-connect/" + code,
	})
}
