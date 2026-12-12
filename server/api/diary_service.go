package api

import (
	"context"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/pkg/errors"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"

	"github.com/usememos/memos/core/diary"
	"github.com/usememos/memos/internal/clientip"
	apipb "github.com/usememos/memos/proto/gen/api"
	"github.com/usememos/memos/server/auth"
	"github.com/usememos/memos/store"
)

const (
	diaryCookieMetadata  = "diary-cookie"
	diarySetCookieHeader = "Memos-Diary-Set-Cookie"
)

func readDiaryCookie(ctx context.Context) string {
	md, _ := metadata.FromIncomingContext(ctx)
	if token := md.Get(diaryCookieMetadata); len(token) > 0 {
		return token[0]
	}
	cookies := http.Header{"Cookie": md.Get("cookie")}
	r := http.Request{Header: cookies}
	cookie, err := r.Cookie(auth.DiaryCookieName)
	if err != nil {
		return ""
	}
	return cookie.Value
}

func setDiaryCookie(ctx context.Context, session diary.Session) error {
	cookie := http.Cookie{
		Name: auth.DiaryCookieName, Value: session.Token, Expires: session.ExpiresAt,
		Path: "/", HttpOnly: true, Secure: isSecureRequest(ctx), SameSite: http.SameSiteLaxMode,
	}
	if session.Token == "" {
		cookie.MaxAge = -1
		cookie.Expires = time.Unix(0, 0)
	}
	if err := SetResponseHeader(ctx, diarySetCookieHeader, cookie.String()); err != nil {
		return status.Errorf(codes.Internal, "failed to set diary cookie: %v", err)
	}
	return nil
}

func diaryError(err error) error {
	switch {
	case errors.Is(err, diary.ErrPassword):
		return status.Error(codes.PermissionDenied, err.Error())
	case errors.Is(err, diary.ErrPasswordLength), errors.Is(err, diary.ErrCalendar), errors.Is(err, diary.ErrVisibility):
		return status.Error(codes.InvalidArgument, err.Error())
	case errors.Is(err, diary.ErrDisabled), errors.Is(err, diary.ErrNoPassword):
		return status.Error(codes.FailedPrecondition, err.Error())
	default:
		return status.Errorf(codes.Internal, "diary operation failed: %v", err)
	}
}

func (s *APIService) diaryUser(ctx context.Context) (*store.User, error) {
	user, err := s.fetchCurrentUser(ctx)
	if err != nil {
		return nil, status.Error(codes.Internal, "failed to get current user")
	}
	if user == nil {
		return nil, status.Error(codes.Unauthenticated, "user not authenticated")
	}
	return user, nil
}

func (s *APIService) requireUnlockedDiary(ctx context.Context, userID int32) error {
	_, unlocked, err := s.diaryService.Status(ctx, userID, readDiaryCookie(ctx), time.Now())
	if err != nil {
		return diaryError(err)
	}
	if !unlocked {
		return status.Error(codes.Unauthenticated, "diary is locked")
	}
	return nil
}

// GetDiaryStatus returns the user's diary availability without refreshing it.
func (s *APIService) GetDiaryStatus(ctx context.Context, _ *apipb.GetDiaryStatusRequest) (*apipb.GetDiaryStatusResponse, error) {
	user, err := s.diaryUser(ctx)
	if err != nil {
		return nil, err
	}
	enabled, unlocked, err := s.diaryService.Status(ctx, user.ID, readDiaryCookie(ctx), time.Now())
	if err != nil {
		return nil, diaryError(err)
	}
	return &apipb.GetDiaryStatusResponse{Enabled: enabled, Unlocked: unlocked}, nil
}

// VerifyDiaryPassword checks a diary password and opens its unlock session.
func (s *APIService) VerifyDiaryPassword(ctx context.Context, req *apipb.VerifyDiaryPasswordRequest) (*emptypb.Empty, error) {
	user, err := s.diaryUser(ctx)
	if err != nil {
		return nil, err
	}
	attempt, err := s.reserveDiaryPasswordAttempt(ctx, user)
	if err != nil {
		return nil, err
	}
	session, err := s.diaryService.Verify(ctx, user.ID, req.GetPassword(), time.Now())
	if err != nil {
		return nil, diaryError(err)
	}
	attempt.succeeded()
	return &emptypb.Empty{}, setDiaryCookie(ctx, session)
}

func (s *APIService) reserveDiaryPasswordAttempt(ctx context.Context, user *store.User) (*signInAttempt, error) {
	return s.reserveSignIn("diary:"+clientip.FromContext(ctx), "diary:"+userKey(user.ID))
}

// LockDiary ends the current diary unlock session.
func (s *APIService) LockDiary(ctx context.Context, _ *apipb.LockDiaryRequest) (*emptypb.Empty, error) {
	user, err := s.diaryUser(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.diaryService.Lock(ctx, user.ID, readDiaryCookie(ctx), time.Now()); err != nil {
		return nil, diaryError(err)
	}
	return &emptypb.Empty{}, setDiaryCookie(ctx, diary.Session{})
}

// SetDiaryPassword enables the diary or changes its existing password.
func (s *APIService) SetDiaryPassword(ctx context.Context, req *apipb.SetDiaryPasswordRequest) (*emptypb.Empty, error) {
	user, err := s.diaryUser(ctx)
	if err != nil {
		return nil, err
	}
	attempt, err := s.reserveDiaryPasswordAttempt(ctx, user)
	if err != nil {
		return nil, err
	}
	if err := s.diaryService.SetPassword(ctx, user.ID, req.GetCurrentPassword(), req.GetPassword()); err != nil {
		if !errors.Is(err, diary.ErrPassword) {
			attempt.succeeded()
		}
		return nil, diaryError(err)
	}
	attempt.succeeded()
	return &emptypb.Empty{}, setDiaryCookie(ctx, diary.Session{})
}

// ResetDiaryPassword replaces the diary password using the account password.
func (s *APIService) ResetDiaryPassword(ctx context.Context, req *apipb.ResetDiaryPasswordRequest) (*emptypb.Empty, error) {
	user, err := s.diaryUser(ctx)
	if err != nil {
		return nil, err
	}
	attempt, err := s.reserveDiaryPasswordAttempt(ctx, user)
	if err != nil {
		return nil, err
	}
	if err := s.diaryService.ResetPassword(ctx, user, req.GetAccountPassword(), req.GetPassword()); err != nil {
		if !errors.Is(err, diary.ErrPassword) {
			attempt.succeeded()
		}
		return nil, diaryError(err)
	}
	attempt.succeeded()
	return &emptypb.Empty{}, setDiaryCookie(ctx, diary.Session{})
}

// DisableDiary locks the diary while keeping its entries.
func (s *APIService) DisableDiary(ctx context.Context, _ *apipb.DisableDiaryRequest) (*emptypb.Empty, error) {
	user, err := s.diaryUser(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.diaryService.Disable(ctx, user.ID); err != nil {
		return nil, diaryError(err)
	}
	return &emptypb.Empty{}, setDiaryCookie(ctx, diary.Session{})
}

// ListDiaryMemos returns the unlocked user's diary timeline and calendar.
func (s *APIService) ListDiaryMemos(ctx context.Context, req *apipb.ListDiaryMemosRequest) (*apipb.ListDiaryMemosResponse, error) {
	user, err := s.diaryUser(ctx)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	session, err := s.diaryService.Refresh(ctx, user.ID, readDiaryCookie(ctx), now)
	if err != nil {
		return nil, diaryError(err)
	}
	if session.Token == "" {
		return nil, status.Error(codes.Unauthenticated, "diary is locked")
	}
	if req.GetFilter() != "" {
		if err := s.validateMemoFilterForUser(ctx, req.GetFilter(), user); err != nil {
			return nil, err
		}
	}

	query := diary.TimelineQuery{
		Date: req.GetDate(), Month: req.GetMonth(), Tag: req.GetTag(), TimeZone: req.GetTimeZone(),
		Filter: req.GetFilter(), Limit: normalizePageSize(req.GetPageSize()),
	}
	if req.GetPageToken() != "" {
		var pageToken apipb.PageToken
		if err := unmarshalPageToken(req.GetPageToken(), &pageToken); err != nil {
			return nil, status.Errorf(codes.InvalidArgument, "invalid page token: %v", err)
		}
		query.Limit = normalizePageSize(pageToken.Limit)
		query.Offset = max(int(pageToken.Offset), 0)
	}
	page, err := s.diaryService.List(ctx, user.ID, query, now)
	if err != nil {
		return nil, diaryError(err)
	}

	memos, err := s.convertDiaryMemos(ctx, page.Memos, user)
	if err != nil {
		return nil, diaryError(err)
	}
	response := &apipb.ListDiaryMemosResponse{
		Memos: memos, Dates: slices.Sorted(maps.Keys(page.DateCounts)), Tags: slices.Sorted(maps.Keys(page.TagCounts)),
		DateCounts: page.DateCounts, TagCounts: page.TagCounts,
	}
	if page.HasNextPage {
		response.NextPageToken, err = getPageToken(query.Limit, query.Offset+query.Limit)
		if err != nil {
			return nil, diaryError(err)
		}
	}
	return response, setDiaryCookie(ctx, session)
}

func (s *APIService) convertDiaryMemos(ctx context.Context, memos []*store.Memo, user *store.User) ([]*apipb.Memo, error) {
	result := make([]*apipb.Memo, 0, len(memos))
	if len(memos) == 0 {
		return result, nil
	}
	ids := make([]int32, 0, len(memos))
	for _, memo := range memos {
		ids = append(ids, memo.ID)
	}
	attachments, err := s.Store.ListAttachments(ctx, &store.FindAttachment{MemoIDList: ids})
	if err != nil {
		return nil, errors.Wrap(err, "list diary attachments")
	}
	attachmentsByMemo := make(map[int32][]*store.Attachment)
	for _, attachment := range attachments {
		attachmentsByMemo[*attachment.MemoID] = append(attachmentsByMemo[*attachment.MemoID], attachment)
	}
	relations, err := s.batchConvertMemoRelations(ctx, memos, false)
	if err != nil {
		return nil, errors.Wrap(err, "list diary relations")
	}
	creators := map[int32]*store.User{user.ID: user}
	for _, memo := range memos {
		message, err := s.convertMemoFromStoreWithCreators(ctx, memo, nil, attachmentsByMemo[memo.ID], relations[memo.ID], creators)
		if err != nil {
			return nil, errors.Wrap(err, "convert diary memo")
		}
		result = append(result, message)
	}
	return result, nil
}

// getNamedMemo also supports an unlocked owner's direct diary memo actions.
func (s *APIService) getNamedMemo(ctx context.Context, find store.FindMemo) (*store.Memo, error) {
	find.DiaryScope = store.IncludeDiary
	memo, err := s.Store.GetMemo(ctx, &find)
	if err != nil || memo == nil || !memo.Diary {
		return memo, err
	}
	if auth.GetUserID(ctx) != memo.CreatorID {
		return nil, nil
	}
	if err := s.requireUnlockedDiary(ctx, memo.CreatorID); err != nil {
		return nil, err
	}
	return memo, nil
}

func isDiarySetCookieHeader(key string) bool {
	return strings.EqualFold(key, diarySetCookieHeader)
}
