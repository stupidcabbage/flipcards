package study

import (
	"context"
	"errors"
	"time"
)

var (
	ErrMissing     = errors.New("no card or translation found")
	ErrConflict    = errors.New("card has already been reviewed or is not due")
	ErrUnavailable = errors.New("dictionary unavailable")
)

type Store interface {
	Add(context.Context, Card, time.Time) (Card, error)
	Next(context.Context, Direction, time.Time) (Card, Progress, error)
	Load(context.Context, int64, Direction) (Card, Progress, error)
	Save(context.Context, int64, Direction, Progress) error
}

type Dictionary interface {
	Lookup(context.Context, string) (string, error)
}

type Service struct {
	Store      Store
	Dictionary Dictionary
	Now        func() time.Time
}

type Question struct {
	ID         int64  `json:"id"`
	Prompt     string `json:"prompt"`
	Revision   int64  `json:"revision"`
	Dictionary bool   `json:"dictionary"`
}

func (s Service) Add(ctx context.Context, en, ru string) (Card, error) {
	return s.add(ctx, en, ru, false)
}

func (s Service) Import(ctx context.Context, en string) (Card, error) {
	ru, err := s.Translate(ctx, en)
	if err != nil {
		return Card{}, err
	}
	return s.add(ctx, en, ru, true)
}

func (s Service) add(ctx context.Context, en, ru string, dictionary bool) (Card, error) {
	card, err := NewCard(en, ru)
	if err != nil {
		return Card{}, err
	}
	card.Dictionary = dictionary
	return s.Store.Add(ctx, card, s.Now())
}

func (s Service) Translate(ctx context.Context, en string) (string, error) {
	en = spaces(en)
	if !validText(en) {
		return "", ErrInvalid
	}
	if s.Dictionary == nil {
		return "", ErrUnavailable
	}
	ru, err := s.Dictionary.Lookup(ctx, en)
	if err == nil && ru == "" {
		return "", ErrMissing
	}
	return ru, err
}

func (s Service) Next(ctx context.Context, dir Direction) (Question, error) {
	if dir != EnglishToRussian && dir != RussianToEnglish {
		return Question{}, ErrInvalid
	}
	card, progress, err := s.Store.Next(ctx, dir, s.Now())
	if err != nil {
		return Question{}, err
	}
	prompt, _ := card.Question(dir)
	return Question{ID: card.ID, Prompt: prompt, Revision: progress.Revision, Dictionary: card.Dictionary}, nil
}

func (s Service) Answer(ctx context.Context, id int64, dir Direction, revision int64, answer string) (Result, error) {
	if dir != EnglishToRussian && dir != RussianToEnglish {
		return Result{}, ErrInvalid
	}
	card, progress, err := s.Store.Load(ctx, id, dir)
	if err != nil {
		return Result{}, err
	}
	now := s.Now()
	if progress.Revision != revision || progress.Due.After(now) {
		return Result{}, ErrConflict
	}
	result, _ := card.Review(dir, progress, answer, now)
	return result, s.Store.Save(ctx, id, dir, result.Progress)
}
