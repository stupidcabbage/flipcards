package study

import (
	"context"
	"errors"
	"testing"
)

type lookupFunc func(context.Context, string) (string, error)

func (f lookupFunc) Lookup(c context.Context, s string) (string, error) { return f(c, s) }

func TestLookup(t *testing.T) {
	ctx := context.Background()
	if _, err := (Service{}).Translate(ctx, " "); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	if _, err := (Service{}).Translate(ctx, "take off"); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
	failure := errors.New("upstream")
	for _, tc := range []struct {
		translation    string
		upstream, want error
	}{
		{"взлетать", nil, nil}, {"", nil, ErrMissing}, {"", failure, failure},
	} {
		app := Service{Dictionary: lookupFunc(func(_ context.Context, s string) (string, error) {
			if s != "take off" {
				t.Fatal(s)
			}
			return tc.translation, tc.upstream
		})}
		got, err := app.Translate(ctx, " take  off ")
		if got != tc.translation || !errors.Is(err, tc.want) {
			t.Fatalf("%q %v", got, err)
		}
	}
}
