package service

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/GLEZH/linkshrtservice/internal/audit"
	"github.com/GLEZH/linkshrtservice/internal/auth"
	"github.com/GLEZH/linkshrtservice/internal/entity"
	"github.com/GLEZH/linkshrtservice/internal/repository"
)

type recordingAuditor struct {
	events []audit.Event
}

func (a *recordingAuditor) Notify(_ context.Context, event audit.Event) {
	a.events = append(a.events, event)
}

func TestShortener_ShortURL(t *testing.T) {
	shortener := New("http://localhost:8080/", repository.NewURLStorage(), nil)
	if got := shortener.ShortURL("abc"); got != "http://localhost:8080/abc" {
		t.Errorf("ShortURL() = %q, want %q", got, "http://localhost:8080/abc")
	}
}

func TestShortener_ShortenURL(t *testing.T) {
	auditor := &recordingAuditor{}
	shortener := New("http://localhost:8080", repository.NewURLStorage(), auditor)
	ctx := auth.WithUserID(context.Background(), "owner")

	got, err := shortener.ShortenURL(ctx, "  https://example.com  ")
	if err != nil {
		t.Fatalf("ShortenURL() error = %v", err)
	}
	if got != "http://localhost:8080/1" {
		t.Errorf("ShortenURL() = %q, want %q", got, "http://localhost:8080/1")
	}
	if len(auditor.events) != 1 || auditor.events[0].Action != audit.ActionShorten ||
		auditor.events[0].UserID != "owner" || auditor.events[0].URL != "https://example.com" {
		t.Errorf("audit events = %+v, want one shorten event", auditor.events)
	}

	got, err = shortener.ShortenURL(ctx, "https://example.com")
	if !errors.Is(err, entity.ErrURLAlreadyExists) {
		t.Fatalf("duplicate ShortenURL() error = %v, want %v", err, entity.ErrURLAlreadyExists)
	}
	if got != "http://localhost:8080/1" {
		t.Errorf("duplicate ShortenURL() = %q, want existing short URL", got)
	}
	if len(auditor.events) != 1 {
		t.Errorf("audit events count = %d, want 1", len(auditor.events))
	}
}

func TestShortener_ShortenURLErrors(t *testing.T) {
	shortener := New("http://localhost:8080", repository.NewURLStorage(), nil)
	tests := []struct {
		name string
		ctx  context.Context
		url  string
		want error
	}{
		{name: "empty URL", ctx: auth.WithUserID(context.Background(), "owner"), url: "  ", want: entity.ErrInvalidURL},
		{name: "missing user", ctx: context.Background(), url: "https://example.com", want: entity.ErrUserIDNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := shortener.ShortenURL(tt.ctx, tt.url); !errors.Is(err, tt.want) {
				t.Errorf("ShortenURL() error = %v, want %v", err, tt.want)
			}
		})
	}
}

func TestShortener_ShortenURLs(t *testing.T) {
	shortener := New("http://localhost:8080", repository.NewURLStorage(), nil)
	ctx := auth.WithUserID(context.Background(), "owner")

	got, err := shortener.ShortenURLs(ctx, []string{"https://a.example.com", " https://b.example.com "})
	if err != nil {
		t.Fatalf("ShortenURLs() error = %v", err)
	}
	want := []string{"http://localhost:8080/1", "http://localhost:8080/2"}
	if !slices.Equal(got, want) {
		t.Errorf("ShortenURLs() = %v, want %v", got, want)
	}

	tests := []struct {
		name string
		ctx  context.Context
		urls []string
		want error
	}{
		{name: "empty batch", ctx: ctx, want: entity.ErrInvalidURL},
		{name: "empty URL", ctx: ctx, urls: []string{"https://c.example.com", ""}, want: entity.ErrInvalidURL},
		{name: "missing user", ctx: context.Background(), urls: []string{"https://c.example.com"}, want: entity.ErrUserIDNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := shortener.ShortenURLs(tt.ctx, tt.urls); !errors.Is(err, tt.want) {
				t.Errorf("ShortenURLs() error = %v, want %v", err, tt.want)
			}
		})
	}
}

func TestShortener_ExpandURL(t *testing.T) {
	auditor := &recordingAuditor{}
	storage := repository.NewURLStorage()
	shortener := New("http://localhost:8080", storage, auditor)
	ctx := auth.WithUserID(context.Background(), "owner")
	if _, err := storage.SaveBatch(ctx, []entity.URL{
		{OriginalURL: "https://example.com", UserID: "owner"},
		{OriginalURL: "https://deleted.example.com", UserID: "owner"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := storage.DeleteBatch(ctx, "owner", []string{"2"}); err != nil {
		t.Fatal(err)
	}

	got, err := shortener.ExpandURL(ctx, "1")
	if err != nil {
		t.Fatalf("ExpandURL() error = %v", err)
	}
	if got != "https://example.com" {
		t.Errorf("ExpandURL() = %q, want %q", got, "https://example.com")
	}
	if len(auditor.events) != 1 || auditor.events[0].Action != audit.ActionFollow || auditor.events[0].URL != got {
		t.Errorf("audit events = %+v, want one follow event", auditor.events)
	}

	for _, tt := range []struct {
		id   string
		want error
	}{
		{id: "", want: entity.ErrInvalidURL},
		{id: "missing", want: entity.ErrURLNotFound},
		{id: "2", want: entity.ErrURLDeleted},
	} {
		if _, err := shortener.ExpandURL(ctx, tt.id); !errors.Is(err, tt.want) {
			t.Errorf("ExpandURL(%q) error = %v, want %v", tt.id, err, tt.want)
		}
	}
	if len(auditor.events) != 1 {
		t.Errorf("audit events count = %d, want 1", len(auditor.events))
	}
}

func TestShortener_ListUserURLs(t *testing.T) {
	shortener := New("http://localhost:8080", repository.NewURLStorage(), nil)
	ownerCtx := auth.WithUserID(context.Background(), "owner")
	if _, err := shortener.ShortenURL(ownerCtx, "https://example.com"); err != nil {
		t.Fatal(err)
	}

	urls, err := shortener.ListUserURLs(ownerCtx)
	if err != nil {
		t.Fatalf("ListUserURLs() error = %v", err)
	}
	if len(urls) != 1 || urls[0].OriginalURL != "https://example.com" {
		t.Errorf("ListUserURLs() = %+v, want one owner URL", urls)
	}

	urls, err = shortener.ListUserURLs(auth.WithUserID(context.Background(), "other"))
	if err != nil || len(urls) != 0 {
		t.Errorf("ListUserURLs(other) = %+v, error = %v, want empty", urls, err)
	}

	if _, err := shortener.ListUserURLs(context.Background()); !errors.Is(err, entity.ErrUserIDNotFound) {
		t.Errorf("ListUserURLs() without user error = %v, want %v", err, entity.ErrUserIDNotFound)
	}
}
