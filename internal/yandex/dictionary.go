package yandex

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"

	"github.com/stupidcabbage/flipcards/internal/study"
)

type Dictionary struct {
	Key    string
	Client *http.Client
}

func (d Dictionary) Lookup(ctx context.Context, text string) (string, error) {
	params := url.Values{"key": {d.Key}, "lang": {"en-ru"}, "text": {text}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://dictionary.yandex.net/api/v1/dicservice.json/lookup?"+params.Encode(), nil)
	if err != nil {
		return "", study.ErrUnavailable
	}
	res, err := d.Client.Do(req)
	if err != nil {
		return "", study.ErrUnavailable
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("%w: HTTP %d", study.ErrUnavailable, res.StatusCode)
	}
	var data struct {
		Definitions []struct {
			Translations []struct {
				Text string `json:"text"`
			} `json:"tr"`
		} `json:"def"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&data); err != nil {
		return "", study.ErrUnavailable
	}
	for _, def := range data.Definitions {
		for _, tr := range def.Translations {
			if tr.Text != "" {
				return tr.Text, nil
			}
		}
	}
	return "", nil
}
