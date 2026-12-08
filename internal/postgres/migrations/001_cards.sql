CREATE TABLE cards (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    english text NOT NULL,
    russian text NOT NULL,
    UNIQUE (english, russian)
);

CREATE TABLE progress (
    card_id bigint NOT NULL REFERENCES cards(id) ON DELETE CASCADE,
    direction text NOT NULL CHECK (direction IN ('en-ru', 'ru-en')),
    level integer NOT NULL DEFAULT 0 CHECK (level BETWEEN 0 AND 7),
    due timestamptz NOT NULL,
    revision bigint NOT NULL DEFAULT 0,
    PRIMARY KEY (card_id, direction)
);

CREATE INDEX progress_queue ON progress (direction, due, card_id);
