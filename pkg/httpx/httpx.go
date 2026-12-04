// Package httpx fournit un helper générique pour appeler des API JSON
// authentifiées par Bearer token.
package httpx

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
)

// maxErrorBody limite la taille du body lu en cas d'erreur HTTP.
const maxErrorBody = 1 << 20 // 1 MiB

// HTTPError est retournée quand le serveur répond avec un statut hors 2xx.
type HTTPError struct {
	StatusCode int
	Body       []byte
}

func (e *HTTPError) Error() string {
	return fmt.Sprintf("http %d: %s", e.StatusCode, string(e.Body))
}

// Do exécute une requête HTTP avec client.Do, ajoute le header
// "Authorization: Bearer <token>" et décode la réponse JSON dans T.
//
//   - client nil => http.DefaultClient
//   - token vide => pas de header Authorization
//   - body nil   => pas de body ; sinon encodé en JSON
//   - réponse vide (ex. 204) => valeur zéro de T, sans erreur
func Do[T any](ctx context.Context, client *http.Client, method, url, token string, body any) (T, error) {
	var zero T

	if client == nil {
		client = http.DefaultClient
	}

	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return zero, fmt.Errorf("encode body: %w", err)
		}
		reader = bytes.NewReader(b)
	}

	req, err := http.NewRequestWithContext(ctx, method, url, reader)
	if err != nil {
		return zero, fmt.Errorf("new request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}

	resp, err := client.Do(req)
	if err != nil {
		return zero, fmt.Errorf("do request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBody))
		return zero, &HTTPError{StatusCode: resp.StatusCode, Body: b}
	}

	var out T
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		if errors.Is(err, io.EOF) { // body vide
			return zero, nil
		}
		return zero, fmt.Errorf("decode response: %w", err)
	}
	return out, nil
}
