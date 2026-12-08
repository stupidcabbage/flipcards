package postgres

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/stupidcabbage/flipcards/internal/study"
)

//go:embed migrations/*.sql
var migrations embed.FS

type Store struct{ db *sql.DB }

func Open(ctx context.Context, url string) (*Store, error) {
	db, err := sql.Open("pgx", url)
	if err != nil {
		return nil, err
	}
	if err = db.PingContext(ctx); err != nil {
		db.Close()
		return nil, err
	}
	return &Store{db: db}, nil
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) Migrate(ctx context.Context) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(76172401)"); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "CREATE TABLE IF NOT EXISTS schema_migrations (name text PRIMARY KEY)"); err != nil {
		return err
	}
	files, err := migrations.ReadDir("migrations")
	if err != nil {
		return err
	}
	for _, file := range files {
		var applied bool
		if err = tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM schema_migrations WHERE name=$1)", file.Name()).Scan(&applied); err != nil {
			return err
		}
		if applied {
			continue
		}
		body, err := migrations.ReadFile("migrations/" + file.Name())
		if err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, string(body)); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, "INSERT INTO schema_migrations VALUES ($1)", file.Name()); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) Add(ctx context.Context, c study.Card, now time.Time) (study.Card, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return study.Card{}, err
	}
	defer tx.Rollback()
	err = tx.QueryRowContext(ctx, `
 INSERT INTO cards (english,russian,dictionary) VALUES ($1,$2,$3)
 ON CONFLICT (english,russian) DO UPDATE SET english=EXCLUDED.english
 RETURNING id,dictionary`, c.English, c.Russian, c.Dictionary).Scan(&c.ID, &c.Dictionary)
	if err != nil {
		return study.Card{}, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO progress (card_id,direction,due)
 VALUES ($1,'en-ru',$2),($1,'ru-en',$2) ON CONFLICT DO NOTHING`, c.ID, now)
	if err != nil {
		return study.Card{}, err
	}
	return c, tx.Commit()
}

const selectCard = `SELECT c.id,c.english,c.russian,c.dictionary,p.level,p.due,p.revision
 FROM progress p JOIN cards c ON c.id=p.card_id WHERE p.direction=$1`

func scan(row *sql.Row) (study.Card, study.Progress, error) {
	var c study.Card
	var p study.Progress
	err := row.Scan(&c.ID, &c.English, &c.Russian, &c.Dictionary, &p.Level, &p.Due, &p.Revision)
	if errors.Is(err, sql.ErrNoRows) {
		err = study.ErrMissing
	}
	return c, p, err
}

func (s *Store) Next(ctx context.Context, dir study.Direction, now time.Time) (study.Card, study.Progress, error) {
	return scan(s.db.QueryRowContext(ctx, selectCard+" AND p.due <= $2 ORDER BY p.due,p.card_id LIMIT 1", dir, now))
}

func (s *Store) Load(ctx context.Context, id int64, dir study.Direction) (study.Card, study.Progress, error) {
	return scan(s.db.QueryRowContext(ctx, selectCard+" AND p.card_id=$2", dir, id))
}

func (s *Store) Save(ctx context.Context, id int64, dir study.Direction, p study.Progress) error {
	res, err := s.db.ExecContext(ctx, `UPDATE progress SET level=$3,due=$4,revision=$5
 WHERE card_id=$1 AND direction=$2 AND revision=$5-1`, id, dir, p.Level, p.Due, p.Revision)
	if err != nil {
		return err
	}
	count, err := res.RowsAffected()
	if err == nil && count == 0 {
		return study.ErrConflict
	}
	return err
}
