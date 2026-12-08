package httpapi

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/stupidcabbage/flipcards/internal/study"
)

func New(app study.Service, studyToken, ingestToken string) http.Handler {
	mux := http.NewServeMux()
	onlyStudy := authorize(studyToken)
	canAdd := authorize(studyToken, ingestToken)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	mux.HandleFunc("POST /api/cards", canAdd(func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			English string `json:"english"`
			Russian string `json:"russian"`
		}
		if !decode(w, r, &input) {
			return
		}
		card, err := app.Add(r.Context(), input.English, input.Russian)
		reply(w, card, err)
	}))
	mux.HandleFunc("POST /api/imports", canAdd(func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			English string `json:"english"`
		}
		if !decode(w, r, &input) {
			return
		}
		translation, err := app.Translate(r.Context(), input.English)
		if errors.Is(err, study.ErrMissing) || errors.Is(err, study.ErrUnavailable) {
			write(w, 200, map[string]string{"status": "translation_required"})
			return
		}
		if err != nil {
			reply(w, nil, err)
			return
		}
		reply(w, struct {
			Status         string `json:"status"`
			Translation    string `json:"translation"`
			Attribution    string `json:"attribution"`
			AttributionURL string `json:"attribution_url"`
		}{"translation_suggested", translation, "Реализовано с помощью сервиса «API Яндекс.Словарь»", "https://api.yandex.ru/dictionary/"}, err)
	}))
	mux.HandleFunc("GET /api/reviews/next", onlyStudy(func(w http.ResponseWriter, r *http.Request) {
		q, err := app.Next(r.Context(), study.Direction(r.URL.Query().Get("direction")))
		if errors.Is(err, study.ErrMissing) {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		reply(w, q, err)
	}))
	mux.HandleFunc("POST /api/reviews/{id}", onlyStudy(func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || id < 1 {
			reply(w, nil, study.ErrInvalid)
			return
		}
		var input struct {
			Direction study.Direction `json:"direction"`
			Revision  *int64          `json:"revision"`
			Answer    string          `json:"answer"`
		}
		if !decode(w, r, &input) {
			return
		}
		if input.Revision == nil || *input.Revision < 0 {
			reply(w, nil, study.ErrInvalid)
			return
		}
		result, err := app.Answer(r.Context(), id, input.Direction, *input.Revision, input.Answer)
		reply(w, result, err)
	}))
	return mux
}

func authorize(tokens ...string) func(http.HandlerFunc) http.HandlerFunc {
	var allowed [][32]byte
	for _, token := range tokens {
		if token != "" {
			allowed = append(allowed, sha256.Sum256([]byte(token)))
		}
	}
	return func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
			digest := sha256.Sum256([]byte(token))
			match := 0
			for _, expected := range allowed {
				match |= subtle.ConstantTimeCompare(digest[:], expected[:])
			}
			if !ok || match != 1 {
				write(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
				return
			}
			next(w, r)
		}
	}
}

func decode(w http.ResponseWriter, r *http.Request, value any) bool {
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192))
	d.DisallowUnknownFields()
	if d.Decode(value) != nil || d.Decode(new(any)) != io.EOF {
		reply(w, nil, study.ErrInvalid)
		return false
	}
	return true
}

func reply(w http.ResponseWriter, value any, err error) {
	switch {
	case err == nil:
		write(w, http.StatusOK, value)
		return
	case errors.Is(err, study.ErrInvalid):
		write(w, 400, map[string]string{"error": err.Error()})
	case errors.Is(err, study.ErrMissing):
		write(w, 404, map[string]string{"error": err.Error()})
	case errors.Is(err, study.ErrConflict):
		write(w, 409, map[string]string{"error": err.Error()})
	case errors.Is(err, study.ErrUnavailable):
		write(w, 503, map[string]string{"error": "dictionary unavailable"})
	default:
		slog.Error("API request failed", "error", err)
		write(w, 500, map[string]string{"error": "internal error"})
	}
}

func write(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
