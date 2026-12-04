package httpx

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

type user struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

func TestDo_GET_SetsBearerAndDecodes(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("method = %s, want GET", r.Method)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer secret" {
			t.Errorf("Authorization = %q, want %q", got, "Bearer secret")
		}
		if got := r.Header.Get("Content-Type"); got != "" {
			t.Errorf("Content-Type = %q, want empty for GET without body", got)
		}
		_ = json.NewEncoder(w).Encode(user{ID: 1, Name: "alice"})
	}))
	defer srv.Close()

	got, err := Do[user](context.Background(), srv.Client(), http.MethodGet, srv.URL, "secret", nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != (user{ID: 1, Name: "alice"}) {
		t.Errorf("got %+v", got)
	}
}

func TestDo_POST_SendsJSONBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Content-Type"); got != "application/json" {
			t.Errorf("Content-Type = %q", got)
		}
		var in user
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			t.Fatalf("decode request body: %v", err)
		}
		in.ID = 42
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(in)
	}))
	defer srv.Close()

	got, err := Do[user](context.Background(), srv.Client(), http.MethodPost, srv.URL, "secret", user{Name: "bob"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != (user{ID: 42, Name: "bob"}) {
		t.Errorf("got %+v", got)
	}
}

func TestDo_NoTokenNoAuthHeader(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "" {
			t.Errorf("Authorization = %q, want empty", got)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	if _, err := Do[struct{}](context.Background(), nil, http.MethodDelete, srv.URL, "", nil); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestDo_EmptyBodyReturnsZero(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	got, err := Do[user](context.Background(), srv.Client(), http.MethodGet, srv.URL, "t", nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != (user{}) {
		t.Errorf("got %+v, want zero value", got)
	}
}

func TestDo_Non2xxReturnsHTTPError(t *testing.T) {
	tests := []struct {
		name   string
		status int
		body   string
	}{
		{"unauthorized", http.StatusUnauthorized, `{"error":"invalid token"}`},
		{"not found", http.StatusNotFound, `not found`},
		{"server error", http.StatusInternalServerError, `boom`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tt.status)
				_, _ = w.Write([]byte(tt.body))
			}))
			defer srv.Close()

			_, err := Do[user](context.Background(), srv.Client(), http.MethodGet, srv.URL, "t", nil)
			var httpErr *HTTPError
			if !errors.As(err, &httpErr) {
				t.Fatalf("err = %v, want *HTTPError", err)
			}
			if httpErr.StatusCode != tt.status {
				t.Errorf("status = %d, want %d", httpErr.StatusCode, tt.status)
			}
			if string(httpErr.Body) != tt.body {
				t.Errorf("body = %q, want %q", httpErr.Body, tt.body)
			}
		})
	}
}

func TestDo_InvalidJSON(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{not json`))
	}))
	defer srv.Close()

	if _, err := Do[user](context.Background(), srv.Client(), http.MethodGet, srv.URL, "t", nil); err == nil {
		t.Fatal("expected decode error, got nil")
	}
}

func TestDo_ContextCanceled(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(2 * time.Second):
		}
	}))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	_, err := Do[user](ctx, srv.Client(), http.MethodGet, srv.URL, "t", nil)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want context.DeadlineExceeded", err)
	}
}

func TestDo_UnencodableBody(t *testing.T) {
	_, err := Do[user](context.Background(), nil, http.MethodPost, "http://unused", "t", make(chan int))
	if err == nil {
		t.Fatal("expected encode error, got nil")
	}
}
