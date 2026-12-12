package diary

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"strconv"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/pkg/errors"

	storepb "github.com/usememos/memos/proto/gen/store"
	"github.com/usememos/memos/store"
)

const (
	sessionIdle     = 30 * time.Minute
	sessionAudience = "user.diary-session"
)

// Session contains a signed unlock credential and its expiration time.
type Session struct {
	Token     string
	ExpiresAt time.Time
}

func sessionKey(secret, version string) []byte {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(sessionAudience + ":" + version))
	return mac.Sum(nil)
}

func (s *Service) issue(userID int32, setting *storepb.DiaryUserSetting, now time.Time) (Session, error) {
	expires := jwt.NewNumericDate(now.Add(sessionIdle))
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.RegisteredClaims{
		Subject:   strconv.Itoa(int(userID)),
		Audience:  jwt.ClaimStrings{sessionAudience},
		ExpiresAt: expires,
	}).SignedString(sessionKey(s.secret, setting.GetSessionVersion()))
	if err != nil {
		return Session{}, errors.Wrap(err, "sign diary session")
	}
	return Session{Token: token, ExpiresAt: expires.Time}, nil
}

func validSession(secret string, userID int32, setting *storepb.DiaryUserSetting, token string, now time.Time) bool {
	if !setting.GetEnabled() || token == "" {
		return false
	}
	_, err := jwt.ParseWithClaims(token, &jwt.RegisteredClaims{}, func(*jwt.Token) (any, error) {
		return sessionKey(secret, setting.GetSessionVersion()), nil
	}, jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}), jwt.WithAudience(sessionAudience),
		jwt.WithSubject(strconv.Itoa(int(userID))), jwt.WithExpirationRequired(), jwt.WithTimeFunc(func() time.Time { return now }))
	return err == nil
}

// Status reports whether the diary is enabled and the credential still valid.
func (s *Service) Status(ctx context.Context, userID int32, token string, now time.Time) (enabled, unlocked bool, err error) {
	setting, err := s.setting(ctx, userID)
	if err != nil {
		return false, false, err
	}
	return setting.GetEnabled(), validSession(s.secret, userID, setting, token, now), nil
}

// Unlocked checks whether the caller's cookie can authorize a private file read.
func Unlocked(ctx context.Context, s *store.Store, secret string, userID int32, token string, now time.Time) (bool, error) {
	setting, err := readSetting(ctx, s, userID)
	return validSession(secret, userID, setting, token, now), err
}

// Refresh extends a valid session. The zero result means the diary is locked.
func (s *Service) Refresh(ctx context.Context, userID int32, token string, now time.Time) (Session, error) {
	setting, err := s.setting(ctx, userID)
	if err != nil || !validSession(s.secret, userID, setting, token, now) {
		return Session{}, err
	}
	return s.issue(userID, setting, now)
}

// Lock revokes the user's unlock credentials if the presented session is valid.
func (s *Service) Lock(ctx context.Context, userID int32, token string, now time.Time) error {
	if token == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	setting, err := s.setting(ctx, userID)
	if err != nil || !validSession(s.secret, userID, setting, token, now) {
		return err
	}
	return s.save(ctx, userID, true, setting.GetPasswordHash())
}
