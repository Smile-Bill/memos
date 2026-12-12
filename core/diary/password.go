// Package diary manages private memo diaries, passwords, and unlock sessions.
package diary

import (
	"context"
	"sync"
	"time"

	"github.com/pkg/errors"
	"golang.org/x/crypto/bcrypt"

	"github.com/usememos/memos/internal/random"
	storepb "github.com/usememos/memos/proto/gen/store"
	"github.com/usememos/memos/store"
)

var (
	// ErrPassword means the supplied password does not match.
	ErrPassword = errors.New("incorrect password")
	// ErrPasswordLength means the new password cannot be stored with bcrypt.
	ErrPasswordLength = errors.New("diary password must be between 1 and 72 bytes")
	// ErrDisabled means the diary is disabled.
	ErrDisabled = errors.New("diary is disabled")
	// ErrNoPassword means no diary password has been set.
	ErrNoPassword = errors.New("no diary password has been set")
	// ErrVisibility means a diary memo was given a non-private audience.
	ErrVisibility = errors.New("diary memos must have PRIVATE visibility")
)

// Service applies the diary password and session rules.
type Service struct {
	store  *store.Store
	secret string
	mu     sync.Mutex
}

// New creates the diary service.
func New(s *store.Store, secret string) *Service {
	return &Service{store: s, secret: secret}
}

// ValidateVisibility checks the audience of a diary memo.
func ValidateVisibility(isDiary bool, visibility store.Visibility) error {
	if isDiary && visibility != store.Private {
		return ErrVisibility
	}
	return nil
}

func (s *Service) setting(ctx context.Context, userID int32) (*storepb.DiaryUserSetting, error) {
	return readSetting(ctx, s.store, userID)
}

func readSetting(ctx context.Context, s *store.Store, userID int32) (*storepb.DiaryUserSetting, error) {
	setting, err := s.GetUserSetting(ctx, &store.FindUserSetting{UserID: &userID, Key: storepb.UserSetting_DIARY})
	if err != nil {
		return nil, errors.Wrap(err, "get diary setting")
	}
	return setting.GetDiary(), nil
}

func (s *Service) save(ctx context.Context, userID int32, enabled bool, passwordHash string) error {
	_, err := s.store.UpsertUserSetting(ctx, &storepb.UserSetting{
		UserId: userID,
		Key:    storepb.UserSetting_DIARY,
		Value: &storepb.UserSetting_Diary{Diary: &storepb.DiaryUserSetting{
			Enabled: enabled, PasswordHash: passwordHash, SessionVersion: random.UUID(),
		}},
	})
	return errors.Wrap(err, "save diary setting")
}

func hashPassword(password string) (string, error) {
	if len(password) == 0 || len(password) > 72 {
		return "", ErrPasswordLength
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	return string(hash), errors.Wrap(err, "hash diary password")
}

func checkPassword(hash, password string) error {
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) != nil {
		return ErrPassword
	}
	return nil
}

// SetPassword enables the diary, requiring the current password if one exists.
func (s *Service) SetPassword(ctx context.Context, userID int32, current, password string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	setting, err := s.setting(ctx, userID)
	if err != nil {
		return err
	}
	if hash := setting.GetPasswordHash(); hash != "" {
		if err := checkPassword(hash, current); err != nil {
			return err
		}
	}
	hash, err := hashPassword(password)
	if err != nil {
		return err
	}
	return s.save(ctx, userID, true, hash)
}

// ResetPassword replaces an existing diary password after account verification.
func (s *Service) ResetPassword(ctx context.Context, user *store.User, accountPassword, password string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := checkPassword(user.PasswordHash, accountPassword); err != nil {
		return err
	}
	setting, err := s.setting(ctx, user.ID)
	if err != nil {
		return err
	}
	if setting.GetPasswordHash() == "" {
		return ErrNoPassword
	}
	hash, err := hashPassword(password)
	if err != nil {
		return err
	}
	return s.save(ctx, user.ID, setting.GetEnabled(), hash)
}

// Disable turns off diary access while retaining the password and entries.
func (s *Service) Disable(ctx context.Context, userID int32) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	setting, err := s.setting(ctx, userID)
	if err != nil || !setting.GetEnabled() {
		return err
	}
	return s.save(ctx, userID, false, setting.GetPasswordHash())
}

// Verify checks the diary password and issues an unlock credential.
func (s *Service) Verify(ctx context.Context, userID int32, password string, now time.Time) (Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	setting, err := s.setting(ctx, userID)
	if err != nil {
		return Session{}, err
	}
	if !setting.GetEnabled() {
		return Session{}, ErrDisabled
	}
	if err := checkPassword(setting.GetPasswordHash(), password); err != nil {
		return Session{}, err
	}
	return s.issue(userID, setting, now)
}
