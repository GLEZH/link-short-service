package service

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/GLEZH/linkshrtservice/internal/audit"
	"github.com/GLEZH/linkshrtservice/internal/auth"
	"github.com/GLEZH/linkshrtservice/internal/entity"
)

// URLStorage stores and retrieves shortened URLs for the service
type URLStorage interface {
	Save(context.Context, entity.URL) (entity.URL, error)
	SaveBatch(context.Context, []entity.URL) ([]entity.URL, error)
	Get(context.Context, string) (entity.URL, error)
	GetByUserID(context.Context, string) ([]entity.URL, error)
}

// Auditor receives successful shortening and expansion events
type Auditor interface {
	Notify(context.Context, audit.Event)
}

// Shortener contains URL operations shared by HTTP and gRPC handlers
type Shortener struct {
	baseURL string
	storage URLStorage
	auditor Auditor
}

// New creates a URL shortener service
func New(baseURL string, storage URLStorage, auditor Auditor) *Shortener {
	return &Shortener{
		baseURL: strings.TrimRight(baseURL, "/"),
		storage: storage,
		auditor: auditor,
	}
}

// ShortURL builds the public address of a shortened URL
func (s *Shortener) ShortURL(id string) string {
	return s.baseURL + "/" + id
}

// ShortenURL creates a short URL owned by the current user
func (s *Shortener) ShortenURL(ctx context.Context, originalURL string) (string, error) {
	originalURL = strings.TrimSpace(originalURL)
	if originalURL == "" {
		return "", entity.NewInvalidURLError()
	}
	userID, ok := auth.UserIDFromContext(ctx)
	if !ok {
		return "", entity.NewUserIDNotFoundError()
	}

	url, err := s.storage.Save(ctx, entity.URL{OriginalURL: originalURL, UserID: userID})
	if err != nil {
		var alreadyExists *entity.URLAlreadyExistsError
		if errors.As(err, &alreadyExists) {
			return s.ShortURL(alreadyExists.URL.ID), err
		}
		return "", err
	}
	s.notifyAudit(ctx, audit.ActionShorten, originalURL)

	return s.ShortURL(url.ID), nil
}

// ShortenURLs creates short URLs owned by the current user in request order
func (s *Shortener) ShortenURLs(ctx context.Context, originalURLs []string) ([]string, error) {
	if len(originalURLs) == 0 {
		return nil, entity.NewInvalidURLError()
	}
	userID, ok := auth.UserIDFromContext(ctx)
	if !ok {
		return nil, entity.NewUserIDNotFoundError()
	}

	urls := make([]entity.URL, 0, len(originalURLs))
	for _, originalURL := range originalURLs {
		originalURL = strings.TrimSpace(originalURL)
		if originalURL == "" {
			return nil, entity.NewInvalidURLError()
		}
		urls = append(urls, entity.URL{OriginalURL: originalURL, UserID: userID})
	}

	saved, err := s.storage.SaveBatch(ctx, urls)
	if err != nil {
		return nil, err
	}
	shortURLs := make([]string, 0, len(saved))
	for _, url := range saved {
		shortURLs = append(shortURLs, s.ShortURL(url.ID))
	}

	return shortURLs, nil
}

// ExpandURL returns the original URL for a short ID
func (s *Shortener) ExpandURL(ctx context.Context, id string) (string, error) {
	if id == "" {
		return "", entity.NewInvalidURLError()
	}
	url, err := s.storage.Get(ctx, id)
	if err != nil {
		return "", err
	}
	s.notifyAudit(ctx, audit.ActionFollow, url.OriginalURL)

	return url.OriginalURL, nil
}

// ListUserURLs returns URLs owned by the current user
func (s *Shortener) ListUserURLs(ctx context.Context) ([]entity.URL, error) {
	userID, ok := auth.UserIDFromContext(ctx)
	if !ok {
		return nil, entity.NewUserIDNotFoundError()
	}

	return s.storage.GetByUserID(ctx, userID)
}

func (s *Shortener) notifyAudit(ctx context.Context, action audit.Action, originalURL string) {
	if s.auditor == nil {
		return
	}
	userID, _ := auth.UserIDFromContext(ctx)
	s.auditor.Notify(ctx, audit.Event{
		Timestamp: time.Now().Unix(),
		Action:    action,
		UserID:    userID,
		URL:       originalURL,
	})
}
