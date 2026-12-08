package postgres_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stupidcabbage/flipcards/internal/httpapi"
	"github.com/stupidcabbage/flipcards/internal/postgres"
	"github.com/stupidcabbage/flipcards/internal/study"
)

type dictionary struct{}

func (dictionary) Lookup(_ context.Context, english string) (string, error) {
	if english == "unlisted" {
		return "", nil
	}
	return "перевести", nil
}

func testStore(t *testing.T) *postgres.Store {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is required")
	}
	ctx := context.Background()
	admin, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { admin.Close() })
	schema := fmt.Sprintf("flipcards_test_%d", time.Now().UnixNano())
	if _, err := admin.ExecContext(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := admin.ExecContext(ctx, "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Error(err)
		}
	})
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	store, err := postgres.Open(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	if err := store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	return store
}

func TestStudyFlow(t *testing.T) {
	ctx := context.Background()
	db := testStore(t)
	now := time.Now().UTC().Truncate(time.Microsecond)
	app := study.Service{Store: db, Now: func() time.Time { return now }}
	suffix := now.Format(time.RFC3339Nano)
	a, err := app.Add(ctx, "take off "+suffix, "взлететь")
	if err != nil {
		t.Fatal(err)
	}
	b, err := app.Add(ctx, "appear "+suffix, "появляться")
	if err != nil {
		t.Fatal(err)
	}
	checkNext := func(dir study.Direction, id int64, prompt string) study.Question {
		t.Helper()
		q, err := app.Next(ctx, dir)
		if err != nil || q.ID != id || q.Prompt != prompt {
			t.Fatalf("%+v %v", q, err)
		}
		return q
	}
	q := checkNext(study.EnglishToRussian, a.ID, a.English)
	r, err := app.Answer(ctx, a.ID, study.EnglishToRussian, q.Revision, "взлететь")
	if err != nil || !r.Correct || r.Revision != 1 {
		t.Fatalf("%+v %v", r, err)
	}
	again, err := app.Add(ctx, a.English, a.Russian)
	if err != nil || again.ID != a.ID {
		t.Fatalf("%+v %v", again, err)
	}
	if _, err := app.Answer(ctx, a.ID, study.EnglishToRussian, q.Revision, "взлететь"); !errors.Is(err, study.ErrConflict) {
		t.Fatal(err)
	}
	q = checkNext(study.EnglishToRussian, b.ID, b.English)
	if r, err := app.Answer(ctx, b.ID, study.EnglishToRussian, q.Revision, ""); err != nil || r.Correct {
		t.Fatalf("%+v %v", r, err)
	}
	if _, err := app.Next(ctx, study.EnglishToRussian); !errors.Is(err, study.ErrMissing) {
		t.Fatal(err)
	}
	checkNext(study.RussianToEnglish, a.ID, a.Russian)
	now = now.Add(10 * time.Minute)
	current := checkNext(study.EnglishToRussian, b.ID, b.English)
	if _, err := app.Answer(ctx, b.ID, study.EnglishToRussian, current.Revision-1, "появляться"); !errors.Is(err, study.ErrConflict) {
		t.Fatalf("due card accepted stale revision: %v", err)
	}
	if _, err := app.Add(ctx, "", "invalid"); !errors.Is(err, study.ErrInvalid) {
		t.Fatal(err)
	}
	if _, err := app.Next(ctx, "other"); !errors.Is(err, study.ErrInvalid) {
		t.Fatal(err)
	}
	if _, err := app.Answer(ctx, a.ID, study.EnglishToRussian, 1, ""); !errors.Is(err, study.ErrConflict) {
		t.Fatal(err)
	}
	if _, err := app.Answer(ctx, a.ID, "other", 1, ""); !errors.Is(err, study.ErrInvalid) {
		t.Fatal(err)
	}
	if _, err := app.Answer(ctx, -1, study.EnglishToRussian, 0, ""); !errors.Is(err, study.ErrMissing) {
		t.Fatal(err)
	}
}

func TestHTTPFlow(t *testing.T) {
	db := testStore(t)
	now := time.Now().UTC().Truncate(time.Microsecond)
	app := study.Service{Store: db, Dictionary: dictionary{}, Now: func() time.Time { return now }}
	h := httpapi.New(app, "study", "ingest")
	request := func(method, path, key, body string, want int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if key != "" {
			req.Header.Set("Authorization", "Bearer "+key)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("%s %s => %d: %s", method, path, w.Code, w.Body)
		}
		return w
	}
	request("POST", "/api/cards", "", `{}`, 401)
	request("GET", "/api/reviews/next?direction=en-ru", "ingest", "", 401)
	wMiss := request("POST", "/api/imports", "ingest", `{"english":"unlisted"}`, 200)
	if !strings.Contains(wMiss.Body.String(), "translation_required") {
		t.Fatal(wMiss.Body)
	}
	request("POST", "/api/cards", "ingest", `{"english":"word"} {}`, 400)
	w := request("POST", "/api/imports", "ingest", `{"english":"translate `+now.Format(time.RFC3339Nano)+`"}`, 200)
	var suggestion struct {
		Status      string
		Translation string
	}
	if err := json.Unmarshal(w.Body.Bytes(), &suggestion); err != nil || suggestion.Status != "translation_suggested" || suggestion.Translation != "перевести" {
		t.Fatalf("%s %v", w.Body, err)
	}
	request("GET", "/api/reviews/next?direction=ru-en", "study", "", 204)
	saved := request("POST", "/api/cards", "ingest", `{"english":"translate","russian":"переводить"}`, 200)
	var c study.Card
	if err := json.Unmarshal(saved.Body.Bytes(), &c); err != nil || c.ID == 0 {
		t.Fatalf("%s %v", saved.Body, err)
	}
	q := request("GET", "/api/reviews/next?direction=ru-en", "study", "", 200)
	var question study.Question
	if err := json.Unmarshal(q.Body.Bytes(), &question); err != nil || question.Prompt != "переводить" || strings.Contains(q.Body.String(), "translate") {
		t.Fatalf("%s %v", q.Body, err)
	}
	reviewed := request("POST", fmt.Sprintf("/api/reviews/%d", c.ID), "study", fmt.Sprintf(`{"direction":"ru-en","revision":0,"answer":%q}`, c.English), 200)
	var result study.Result
	if err := json.Unmarshal(reviewed.Body.Bytes(), &result); err != nil || !result.Correct || result.Expected != c.English {
		t.Fatalf("%s %v", reviewed.Body, err)
	}

	request(http.MethodPost, "/api/cards", "ingest", `{"english":"another","russian":"другой"}`, 200)
}

func TestRankByDueBeforeID(t *testing.T) {
	ctx := context.Background()
	db := testStore(t)
	now := time.Now().UTC().Truncate(time.Microsecond)
	app := study.Service{Store: db, Now: func() time.Time { return now }}
	if _, err := app.Add(ctx, "late", "поздно"); err != nil {
		t.Fatal(err)
	}
	now = now.Add(-time.Hour)
	early, err := app.Add(ctx, "early", "рано")
	if err != nil {
		t.Fatal(err)
	}
	now = now.Add(2 * time.Hour)
	q, err := app.Next(ctx, study.EnglishToRussian)
	if err != nil || q.ID != early.ID {
		t.Fatalf("%+v %v", q, err)
	}
}

func TestStoreRejectsOverwritingReview(t *testing.T) {
	ctx := context.Background()
	db := testStore(t)
	now := time.Now().UTC().Truncate(time.Microsecond)
	app := study.Service{Store: db, Now: func() time.Time { return now }}
	card, err := app.Add(ctx, "hello", "привет")
	if err != nil {
		t.Fatal(err)
	}
	const dir = study.EnglishToRussian
	_, original, err := db.Load(ctx, card.ID, dir)
	if err != nil {
		t.Fatal(err)
	}
	right, err := card.Review(dir, original, "привет", now)
	if err != nil {
		t.Fatal(err)
	}
	wrong, err := card.Review(dir, original, "", now)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Save(ctx, card.ID, dir, right.Progress); err != nil {
		t.Fatal(err)
	}
	if err := db.Save(ctx, card.ID, dir, wrong.Progress); !errors.Is(err, study.ErrConflict) {
		t.Fatal(err)
	}
	_, saved, err := db.Load(ctx, card.ID, dir)
	if err != nil || saved.Level != right.Level || !saved.Due.Equal(right.Due) || saved.Revision != right.Revision {
		t.Fatalf("%+v %v", saved, err)
	}
}
