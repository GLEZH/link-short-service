package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/GLEZH/linkshrtservice/internal/audit"
	"github.com/GLEZH/linkshrtservice/internal/auth"
	"github.com/GLEZH/linkshrtservice/internal/entity"
	"github.com/GLEZH/linkshrtservice/internal/repository"
	"github.com/go-chi/chi/v5"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"
)

type brokenStorage struct{}

type recordingAuditor struct {
	events []audit.Event
}

func (a *recordingAuditor) Notify(_ context.Context, event audit.Event) {
	a.events = append(a.events, event)
}

func (s brokenStorage) Save(ctx context.Context, url entity.URL) (entity.URL, error) {
	return entity.URL{}, errors.New("save failed")
}

func (s brokenStorage) SaveBatch(ctx context.Context, urls []entity.URL) ([]entity.URL, error) {
	return nil, errors.New("save batch failed")
}

func (s brokenStorage) Get(ctx context.Context, id string) (entity.URL, error) {
	return entity.URL{}, errors.New("get failed")
}

func (s brokenStorage) GetByUserID(ctx context.Context, userID string) ([]entity.URL, error) {
	return nil, errors.New("get by user failed")
}

func (s brokenStorage) DeleteBatch(ctx context.Context, userID string, ids []string) error {
	return errors.New("delete batch failed")
}

func (s brokenStorage) GetStats(ctx context.Context) (entity.Stats, error) {
	return entity.Stats{}, errors.New("get stats failed")
}

func TestShortenURL_InternalError(t *testing.T) {
	core, logs := observer.New(zapcore.InfoLevel)
	handlers := New("http://localhost:8080", brokenStorage{}, zap.New(core).Sugar(), nil)
	t.Cleanup(func() {
		_ = handlers.Close()
	})

	request := httptest.NewRequest(http.MethodPost, "/", strings.NewReader("http://example.com"))
	request = request.WithContext(auth.WithUserID(request.Context(), "user-id"))
	recorder := httptest.NewRecorder()

	handlers.ShortenURL(recorder, request)

	if recorder.Code != http.StatusInternalServerError {
		t.Fatalf("status code = %d, want %d", recorder.Code, http.StatusInternalServerError)
	}

	if recorder.Body.String() != "" {
		t.Errorf("body = %q, want empty", recorder.Body.String())
	}

	if logs.Len() != 1 {
		t.Fatalf("logs count = %d, want 1", logs.Len())
	}
}

func TestGetStats_InternalError(t *testing.T) {
	core, logs := observer.New(zapcore.InfoLevel)
	handlers := New("http://localhost:8080", brokenStorage{}, zap.New(core).Sugar(), nil)
	t.Cleanup(func() { _ = handlers.Close() })
	recorder := httptest.NewRecorder()
	handlers.GetStats(recorder, httptest.NewRequest(http.MethodGet, "/api/internal/stats", nil))
	if recorder.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusInternalServerError)
	}
	if recorder.Body.Len() != 0 {
		t.Errorf("body = %q, want empty", recorder.Body.String())
	}
	if logs.Len() != 1 {
		t.Errorf("logs count = %d, want 1", logs.Len())
	}
}

func TestHandler_Audit(t *testing.T) {
	tests := []struct {
		name        string
		path        string
		contentType string
		body        string
		wantURL     string
	}{
		{
			name:    "plain shorten",
			path:    "/",
			body:    "https://example.com/plain",
			wantURL: "https://example.com/plain",
		},
		{
			name:        "json shorten",
			path:        "/api/shorten",
			contentType: "application/json",
			body:        `{"url":"https://example.com/json"}`,
			wantURL:     "https://example.com/json",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			auditor := &recordingAuditor{}
			handlers := New("http://localhost:8080", repository.NewURLStorage(), zap.NewNop().Sugar(), nil, auditor)
			t.Cleanup(func() {
				_ = handlers.Close()
			})
			router := chi.NewRouter()
			router.Post("/", handlers.ShortenURL)
			router.Post("/api/shorten", handlers.ShortenURLJSON)

			request := httptest.NewRequest(http.MethodPost, test.path, strings.NewReader(test.body))
			request.Header.Set("Content-Type", test.contentType)
			request = request.WithContext(auth.WithUserID(request.Context(), "user-id"))
			recorder := httptest.NewRecorder()
			router.ServeHTTP(recorder, request)

			if recorder.Code != http.StatusCreated {
				t.Fatalf("status code = %d, want %d", recorder.Code, http.StatusCreated)
			}
			assertAuditEvent(t, auditor.events, audit.ActionShorten, "user-id", test.wantURL)
		})
	}

	t.Run("follow", func(t *testing.T) {
		auditor := &recordingAuditor{}
		storage := repository.NewURLStorage()
		savedURL, err := storage.Save(context.Background(), entity.URL{
			OriginalURL: "https://example.com/follow",
			UserID:      "owner-id",
		})
		if err != nil {
			t.Fatalf("Save() error = %v", err)
		}

		handlers := New("http://localhost:8080", storage, zap.NewNop().Sugar(), nil, auditor)
		t.Cleanup(func() {
			_ = handlers.Close()
		})
		router := chi.NewRouter()
		router.Get("/{id}", handlers.GetURL)
		request := httptest.NewRequest(http.MethodGet, "/"+savedURL.ID, nil)
		request = request.WithContext(auth.WithUserID(request.Context(), "visitor-id"))
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, request)

		if recorder.Code != http.StatusTemporaryRedirect {
			t.Fatalf("status code = %d, want %d", recorder.Code, http.StatusTemporaryRedirect)
		}
		assertAuditEvent(t, auditor.events, audit.ActionFollow, "visitor-id", "https://example.com/follow")
	})
}

func TestHandler_CloseDrainsDeleteQueue(t *testing.T) {
	storage := repository.NewURLStorage()
	savedURL, err := storage.Save(context.Background(), entity.URL{
		OriginalURL: "https://example.com/delete",
		UserID:      "user-id",
	})
	if err != nil {
		t.Fatalf("Save() error = %v", err)
	}

	handlers := New("http://localhost:8080", storage, zap.NewNop().Sugar(), nil)
	request := httptest.NewRequest(http.MethodDelete, "/api/user/urls", strings.NewReader(`["`+savedURL.ID+`"]`))
	request = request.WithContext(auth.WithUserID(request.Context(), "user-id"))
	recorder := httptest.NewRecorder()
	handlers.DeleteUserURLs(recorder, request)

	if recorder.Code != http.StatusAccepted {
		t.Fatalf("status code = %d, want %d", recorder.Code, http.StatusAccepted)
	}
	if err = handlers.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}

	_, err = storage.Get(context.Background(), savedURL.ID)
	if !errors.Is(err, entity.ErrURLDeleted) {
		t.Fatalf("Get() error = %v, want %v", err, entity.ErrURLDeleted)
	}
}

func TestHandler_ShortenBatchAndGetUserURLs(t *testing.T) {
	handlers := New("http://localhost:8080", repository.NewURLStorage(), zap.NewNop().Sugar(), nil)
	t.Cleanup(func() {
		_ = handlers.Close()
	})

	request := httptest.NewRequest(
		http.MethodPost,
		"/api/shorten/batch",
		strings.NewReader(`[
			{"correlation_id":"first","original_url":"https://first.example.com"},
			{"correlation_id":"second","original_url":"https://second.example.com"}
		]`),
	)
	request = request.WithContext(auth.WithUserID(request.Context(), "user-id"))
	recorder := httptest.NewRecorder()
	handlers.ShortenURLBatch(recorder, request)

	if recorder.Code != http.StatusCreated {
		t.Fatalf("batch status code = %d, want %d", recorder.Code, http.StatusCreated)
	}

	var batchResponse []shortenBatchResponse
	if err := json.NewDecoder(recorder.Body).Decode(&batchResponse); err != nil {
		t.Fatalf("decode batch response: %v", err)
	}
	if len(batchResponse) != 2 {
		t.Fatalf("batch response length = %d, want 2", len(batchResponse))
	}
	if batchResponse[0].CorrelationID != "first" || batchResponse[1].CorrelationID != "second" {
		t.Errorf("batch correlation IDs = %q, %q, want first, second", batchResponse[0].CorrelationID, batchResponse[1].CorrelationID)
	}

	request = httptest.NewRequest(http.MethodGet, "/api/user/urls", nil)
	request = request.WithContext(auth.WithUserID(request.Context(), "user-id"))
	recorder = httptest.NewRecorder()
	handlers.GetUserURLs(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("list status code = %d, want %d", recorder.Code, http.StatusOK)
	}

	var listResponse []userURLResponse
	if err := json.NewDecoder(recorder.Body).Decode(&listResponse); err != nil {
		t.Fatalf("decode list response: %v", err)
	}
	if len(listResponse) != 2 {
		t.Fatalf("list response length = %d, want 2", len(listResponse))
	}
	if listResponse[0].OriginalURL != "https://first.example.com" || listResponse[1].OriginalURL != "https://second.example.com" {
		t.Errorf("list response = %+v, want saved URLs", listResponse)
	}
}

func assertAuditEvent(t *testing.T, events []audit.Event, action audit.Action, userID, originalURL string) {
	t.Helper()

	if len(events) != 1 {
		t.Fatalf("events count = %d, want 1", len(events))
	}
	if events[0].Timestamp == 0 {
		t.Error("event timestamp is zero")
	}
	if events[0].Action != action {
		t.Errorf("event action = %q, want %q", events[0].Action, action)
	}
	if events[0].UserID != userID {
		t.Errorf("event user id = %q, want %q", events[0].UserID, userID)
	}
	if events[0].URL != originalURL {
		t.Errorf("event URL = %q, want %q", events[0].URL, originalURL)
	}
}
