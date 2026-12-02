package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/GLEZH/linkshrtservice/internal/entity"
)

func TestURLStorage_Get(t *testing.T) {
	ctx := context.Background()
	storage, err := New("")
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	t.Run("existing url", func(t *testing.T) {
		savedURL, err := storage.Save(ctx, entity.URL{OriginalURL: "http://example.com"})
		if err != nil {
			t.Fatalf("Save() error = %v", err)
		}

		gotURL, err := storage.Get(ctx, savedURL.ID)
		if err != nil {
			t.Fatalf("Get() error = %v", err)
		}

		if gotURL.OriginalURL != savedURL.OriginalURL {
			t.Errorf("OriginalURL = %q, want %q", gotURL.OriginalURL, savedURL.OriginalURL)
		}
	})

	t.Run("missing url", func(t *testing.T) {
		_, err := storage.Get(ctx, "missing")
		if !errors.Is(err, entity.ErrURLNotFound) {
			t.Fatalf("Get() error = %v, want %v", err, entity.ErrURLNotFound)
		}
		if !strings.Contains(err.Error(), "missing") {
			t.Fatalf("Get() error = %v, want id in error", err)
		}
	})
}

func TestURLStorage_Persistence(t *testing.T) {
	ctx := context.Background()
	filePath := filepath.Join(t.TempDir(), "short-url-db.json")
	originalURL := "http://yandex.ru"

	storage, err := New(filePath)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	savedURL, err := storage.Save(ctx, entity.URL{OriginalURL: originalURL, UserID: "user-id"})
	if err != nil {
		t.Fatalf("Save() error = %v", err)
	}
	if err := storage.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}

	data, err := os.ReadFile(filePath)
	if err != nil {
		t.Fatalf("os.ReadFile() error = %v", err)
	}

	var records []record
	if err = json.Unmarshal(data, &records); err != nil {
		t.Fatalf("json.Unmarshal() error = %v", err)
	}

	if len(records) != 1 {
		t.Fatalf("records count = %d, want 1", len(records))
	}

	if records[0].UUID != savedURL.ID {
		t.Errorf("UUID = %q, want %q", records[0].UUID, savedURL.ID)
	}

	if records[0].ShortURL != savedURL.ID {
		t.Errorf("ShortURL = %q, want %q", records[0].ShortURL, savedURL.ID)
	}

	if records[0].OriginalURL != originalURL {
		t.Errorf("OriginalURL = %q, want %q", records[0].OriginalURL, originalURL)
	}

	if records[0].UserID != "user-id" {
		t.Errorf("UserID = %q, want %q", records[0].UserID, "user-id")
	}
	if records[0].IsDeleted {
		t.Error("IsDeleted = true, want false")
	}

	restored, err := New(filePath)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	t.Cleanup(func() {
		_ = restored.Close()
	})

	gotURL, err := restored.Get(ctx, savedURL.ID)
	if err != nil {
		t.Fatalf("Get() error = %v", err)
	}

	if gotURL.OriginalURL != originalURL {
		t.Errorf("OriginalURL = %q, want %q", gotURL.OriginalURL, originalURL)
	}
}

func TestURLStorage_DeleteBatch(t *testing.T) {
	ctx := context.Background()
	storage, err := New("")
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	ownerURL, err := storage.Save(ctx, entity.URL{OriginalURL: "http://owner.example.com", UserID: "owner"})
	if err != nil {
		t.Fatalf("Save() error = %v", err)
	}
	otherURL, err := storage.Save(ctx, entity.URL{OriginalURL: "http://other.example.com", UserID: "other"})
	if err != nil {
		t.Fatalf("Save() error = %v", err)
	}

	if err = storage.DeleteBatch(ctx, "owner", []string{ownerURL.ID, otherURL.ID}); err != nil {
		t.Fatalf("DeleteBatch() error = %v", err)
	}

	_, err = storage.Get(ctx, ownerURL.ID)
	if !errors.Is(err, entity.ErrURLDeleted) {
		t.Fatalf("Get() error = %v, want %v", err, entity.ErrURLDeleted)
	}

	gotURL, err := storage.Get(ctx, otherURL.ID)
	if err != nil {
		t.Fatalf("Get() other url error = %v", err)
	}
	if gotURL.OriginalURL != otherURL.OriginalURL {
		t.Errorf("OriginalURL = %q, want %q", gotURL.OriginalURL, otherURL.OriginalURL)
	}
}

func TestURLStorage_DeleteBatchPersistence(t *testing.T) {
	ctx := context.Background()
	filePath := filepath.Join(t.TempDir(), "short-url-db.json")
	storage, err := New(filePath)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	savedURL, err := storage.Save(ctx, entity.URL{OriginalURL: "http://deleted.example.com", UserID: "user-id"})
	if err != nil {
		t.Fatalf("Save() error = %v", err)
	}
	if err = storage.DeleteBatch(ctx, "user-id", []string{savedURL.ID}); err != nil {
		t.Fatalf("DeleteBatch() error = %v", err)
	}

	data, err := os.ReadFile(filePath)
	if err != nil {
		t.Fatalf("os.ReadFile() error = %v", err)
	}

	var records []record
	if err = json.Unmarshal(data, &records); err != nil {
		t.Fatalf("json.Unmarshal() error = %v", err)
	}
	if len(records) != 1 {
		t.Fatalf("records count = %d, want 1", len(records))
	}
	if !records[0].IsDeleted {
		t.Error("IsDeleted = false, want true")
	}

	restored, err := New(filePath)
	if err != nil {
		t.Fatalf("New() restored error = %v", err)
	}
	_, err = restored.Get(ctx, savedURL.ID)
	if !errors.Is(err, entity.ErrURLDeleted) {
		t.Fatalf("Get() error = %v, want %v", err, entity.ErrURLDeleted)
	}
}

func TestURLStorage_GetByUserID(t *testing.T) {
	ctx := context.Background()
	storage, err := New("")
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	_, err = storage.Save(ctx, entity.URL{OriginalURL: "http://first.example.com", UserID: "first-user"})
	if err != nil {
		t.Fatalf("Save() error = %v", err)
	}
	_, err = storage.Save(ctx, entity.URL{OriginalURL: "http://second.example.com", UserID: "second-user"})
	if err != nil {
		t.Fatalf("Save() error = %v", err)
	}

	urls, err := storage.GetByUserID(ctx, "first-user")
	if err != nil {
		t.Fatalf("GetByUserID() error = %v", err)
	}

	if len(urls) != 1 {
		t.Fatalf("urls count = %d, want 1", len(urls))
	}
	if urls[0].OriginalURL != "http://first.example.com" {
		t.Errorf("OriginalURL = %q, want %q", urls[0].OriginalURL, "http://first.example.com")
	}
}

func TestURLStorage_GetByUserIDSortsNumericIDs(t *testing.T) {
	ctx := context.Background()
	storage := NewURLStorage()
	urls := make([]entity.URL, 12)
	for i := range urls {
		urls[i] = entity.URL{
			OriginalURL: fmt.Sprintf("http://example.com/%d", i),
			UserID:      "user-id",
		}
	}
	if _, err := storage.SaveBatch(ctx, urls); err != nil {
		t.Fatalf("SaveBatch() error = %v", err)
	}

	got, err := storage.GetByUserID(ctx, "user-id")
	if err != nil {
		t.Fatalf("GetByUserID() error = %v", err)
	}
	for i, url := range got {
		wantID := strconv.Itoa(i + 1)
		if url.ID != wantID {
			t.Errorf("urls[%d].ID = %q, want %q", i, url.ID, wantID)
		}
	}
}

func TestURLStorage_BatchPersistence(t *testing.T) {
	ctx := context.Background()
	filePath := filepath.Join(t.TempDir(), "short-url-db.json")

	storage, err := New(filePath)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	savedURLs, err := storage.SaveBatch(ctx, []entity.URL{
		{OriginalURL: "http://yandex.ru", UserID: "user-id"},
		{OriginalURL: "http://practicum.yandex.ru", UserID: "user-id"},
	})
	if err != nil {
		t.Fatalf("SaveBatch() error = %v", err)
	}
	if len(savedURLs) != 2 {
		t.Fatalf("saved urls count = %d, want 2", len(savedURLs))
	}

	restored, err := New(filePath)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	gotURL, err := restored.Get(ctx, savedURLs[1].ID)
	if err != nil {
		t.Fatalf("Get() error = %v", err)
	}

	if gotURL.OriginalURL != "http://practicum.yandex.ru" {
		t.Errorf("OriginalURL = %q, want %q", gotURL.OriginalURL, "http://practicum.yandex.ru")
	}
}

func TestFileURLStorageClosePersistsPendingRecords(t *testing.T) {
	ctx := context.Background()
	dir := filepath.Join(t.TempDir(), "storage")
	path := filepath.Join(dir, "urls.json")
	storage, err := New(path)
	if err != nil {
		t.Fatal(err)
	}
	// The initial write fails, leaving a record that must be saved on Close
	if _, err := storage.Save(ctx, entity.URL{OriginalURL: "https://example.com/pending", UserID: "owner"}); err == nil {
		t.Fatal("Save() error = nil, want missing directory error")
	}
	if err := storage.Close(); err == nil {
		t.Fatal("Close() error = nil, want write error")
	}
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := storage.Close(); err != nil {
		t.Fatalf("Close(): %v", err)
	}
	restored, err := New(path)
	if err != nil {
		t.Fatal(err)
	}
	urls, err := restored.GetByUserID(ctx, "owner")
	if err != nil {
		t.Fatal(err)
	}
	if len(urls) != 1 || urls[0].OriginalURL != "https://example.com/pending" {
		t.Fatalf("restored URLs = %+v, want pending record", urls)
	}
}

func TestURLStorage_GetStats(t *testing.T) {
	ctx := context.Background()
	storage := NewURLStorage()
	stats, err := storage.GetStats(ctx)
	if err != nil || stats != (entity.Stats{}) {
		t.Fatalf("empty stats = %+v, error = %v", stats, err)
	}

	urls, err := storage.SaveBatch(ctx, []entity.URL{
		{OriginalURL: "https://example.com/1", UserID: "first"},
		{OriginalURL: "https://example.com/2", UserID: "first"},
		{OriginalURL: "https://example.com/3", UserID: "second"},
		{OriginalURL: "https://example.com/legacy"},
		{OriginalURL: "https://example.com/1", UserID: "third"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := storage.DeleteBatch(ctx, "second", []string{urls[2].ID}); err != nil {
		t.Fatal(err)
	}
	stats, err = storage.GetStats(ctx)
	want := entity.Stats{URLs: 4, Users: 2}
	if err != nil || stats != want {
		t.Fatalf("stats = %+v, error = %v, want %+v", stats, err, want)
	}
}

func TestFileURLStorage_GetStatsAfterRestore(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "urls.json")
	storage, err := New(path)
	if err != nil {
		t.Fatal(err)
	}
	urls, err := storage.SaveBatch(ctx, []entity.URL{
		{OriginalURL: "https://example.com/1", UserID: "first"},
		{OriginalURL: "https://example.com/2", UserID: "first"},
		{OriginalURL: "https://example.com/3", UserID: "second"},
		{OriginalURL: "https://example.com/1", UserID: "third"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := storage.DeleteBatch(ctx, "second", []string{urls[2].ID}); err != nil {
		t.Fatal(err)
	}
	if err := storage.Close(); err != nil {
		t.Fatal(err)
	}
	restored, err := New(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = restored.Close() })
	for _, s := range []*FileURLStorage{storage, restored} {
		stats, err := s.GetStats(ctx)
		want := entity.Stats{URLs: 3, Users: 2}
		if err != nil || stats != want {
			t.Errorf("stats = %+v, error = %v, want %+v", stats, err, want)
		}
	}
}

func TestURLStorage_GetStatsConcurrent(t *testing.T) {
	ctx := context.Background()
	storage := NewURLStorage()
	var workers sync.WaitGroup
	workers.Go(func() {
		for i := range 100 {
			userID := fmt.Sprintf("user-%d", i)
			if _, err := storage.SaveBatch(ctx, []entity.URL{
				{OriginalURL: fmt.Sprintf("https://example.com/%d/1", i), UserID: userID},
				{OriginalURL: fmt.Sprintf("https://example.com/%d/2", i), UserID: userID},
			}); err != nil {
				t.Error(err)
				return
			}
		}
	})
	workers.Go(func() {
		for range 100 {
			stats, err := storage.GetStats(ctx)
			if err != nil {
				t.Error(err)
				return
			}
			if stats.URLs != 2*stats.Users {
				t.Errorf("inconsistent snapshot: %+v", stats)
				return
			}
		}
	})
	workers.Wait()
	stats, err := storage.GetStats(ctx)
	want := entity.Stats{URLs: 200, Users: 100}
	if err != nil || stats != want {
		t.Errorf("stats = %+v, error = %v, want %+v", stats, err, want)
	}
}
