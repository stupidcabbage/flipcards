package study

import (
	"errors"
	"testing"
	"time"
)

func TestNewCard(t *testing.T) {
	for _, tc := range []struct {
		en, ru string
		valid  bool
	}{
		{" take   off ", " взлетать ", true},
		{"", "слово", false}, {"word", " ", false},
		{string(make([]byte, 501)), "слово", false},
		{"word", string(make([]byte, 501)), false},
	} {
		c, err := NewCard(tc.en, tc.ru)
		if tc.valid {
			if err != nil || c.English != "take off" || c.Russian != "взлетать" {
				t.Fatalf("%+v %v", c, err)
			}
		} else if !errors.Is(err, ErrInvalid) {
			t.Fatalf("want invalid: %v", err)
		}
	}
}

func TestReviewAndIntervals(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	c, _ := NewCard("take off; lift off", "взлететь; пойти в  отрыв")
	for _, tc := range []struct {
		dir              Direction
		answer, expected string
		ok               bool
	}{
		{EnglishToRussian, " ПОЙТИ   В ОТРЫВ ", "взлететь; пойти в отрыв", true},
		{RussianToEnglish, "LIFT OFF", "take off; lift off", true},
		{RussianToEnglish, "take", "take off; lift off", false},
		{EnglishToRussian, "", "взлететь; пойти в отрыв", false},
		{RussianToEnglish, "take off", "take off; lift off", true},
	} {
		question, err := c.Question(tc.dir)
		wantPrompt := c.English
		if tc.dir == RussianToEnglish {
			wantPrompt = c.Russian
		}
		if err != nil || question != wantPrompt {
			t.Fatalf("%q %v", question, err)
		}
		result, err := c.Review(tc.dir, Progress{Level: 2}, tc.answer, now)
		after := 10 * time.Minute
		level := 0
		if tc.ok {
			after = 7 * 24 * time.Hour
			level = 3
		}
		if err != nil || result.Correct != tc.ok || result.Expected != tc.expected || result.Level != level || !result.Due.Equal(now.Add(after)) {
			t.Fatalf("%+v %v", result, err)
		}
	}
	if _, err := c.Question("other"); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	if _, err := c.Review("other", Progress{}, "", now); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	c.Russian = "ёлка;"
	if r, err := c.Review(EnglishToRussian, Progress{}, "", now); err != nil || r.Correct {
		t.Fatalf("%+v %v", r, err)
	}
	for i, days := range []int{1, 3, 7, 14, 30, 60, 90, 90} {
		r, err := c.Review(EnglishToRussian, Progress{Level: i}, "елка", now)
		if err != nil || !r.Correct || r.Level != min(i+1, 7) || !r.Due.Equal(now.Add(time.Duration(days)*24*time.Hour)) {
			t.Fatalf("%+v %v", r, err)
		}
	}
}
