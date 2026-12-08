package study

import (
	"errors"
	"strings"
	"time"
	"unicode/utf8"
)

var ErrInvalid = errors.New("invalid card, answer or direction")

type Direction string

const (
	EnglishToRussian Direction = "en-ru"
	RussianToEnglish Direction = "ru-en"
)

type Card struct {
	ID         int64  `json:"id"`
	English    string `json:"english"`
	Russian    string `json:"russian"`
	Dictionary bool   `json:"dictionary"`
}

type Progress struct {
	Level    int       `json:"level"`
	Due      time.Time `json:"due"`
	Revision int64     `json:"revision"`
}

type Result struct {
	Progress
	Correct  bool   `json:"correct"`
	Expected string `json:"expected"`
}

func spaces(s string) string { return strings.Join(strings.Fields(s), " ") }

func validText(s string) bool {
	return s != "" && utf8.RuneCountInString(s) <= 500 && !strings.ContainsRune(s, 0)
}

func NewCard(en, ru string) (Card, error) {
	en, ru = spaces(en), spaces(ru)
	if !validText(en) || !validText(ru) {
		return Card{}, ErrInvalid
	}
	return Card{English: en, Russian: ru}, nil
}

func (c Card) Question(dir Direction) (string, error) {
	switch dir {
	case EnglishToRussian:
		return c.English, nil
	case RussianToEnglish:
		return c.Russian, nil
	default:
		return "", ErrInvalid
	}
}

func normalize(s string) string {
	return strings.ReplaceAll(strings.ToLower(spaces(s)), "ё", "е")
}

var days = [...]int{1, 3, 7, 14, 30, 60, 90}

func (c Card) Review(dir Direction, p Progress, answer string, now time.Time) (Result, error) {
	expected := c.English
	switch dir {
	case EnglishToRussian:
		expected = c.Russian
	case RussianToEnglish:
	default:
		return Result{}, ErrInvalid
	}
	guess := normalize(answer)
	for _, option := range strings.Split(expected, ";") {
		if guess != "" && guess == normalize(option) {
			index := min(p.Level, len(days)-1)
			return Result{Progress: Progress{Level: index + 1, Due: now.Add(time.Duration(days[index]) * 24 * time.Hour), Revision: p.Revision + 1}, Correct: true, Expected: expected}, nil
		}
	}
	return Result{Progress: Progress{Due: now.Add(10 * time.Minute), Revision: p.Revision + 1}, Expected: expected}, nil
}
