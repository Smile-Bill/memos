package test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/usememos/memos/internal/ratelimit"
	"github.com/usememos/memos/internal/webhook"
	apipb "github.com/usememos/memos/proto/gen/api"
	"github.com/usememos/memos/proto/gen/api/apiconnect"
	"github.com/usememos/memos/server/api"
	"github.com/usememos/memos/server/auth"
	"github.com/usememos/memos/server/fileserver"
)

func directDiaryContext(ctx context.Context, t *testing.T, ts *TestService, password string) context.Context {
	t.Helper()
	setup := api.WithHeaderCarrier(ctx)
	_, err := ts.Service.SetDiaryPassword(setup, &apipb.SetDiaryPasswordRequest{Password: password})
	require.NoError(t, err)
	_, err = ts.Service.VerifyDiaryPassword(setup, &apipb.VerifyDiaryPasswordRequest{Password: password})
	require.NoError(t, err)
	header := http.Header{}
	for key, value := range api.GetHeaderCarrier(setup).All() {
		if strings.HasSuffix(strings.ToLower(key), "set-cookie") {
			header.Add("Set-Cookie", value)
		}
	}
	cookies := (&http.Response{Header: header}).Cookies()
	require.Len(t, cookies, 1)
	return api.WithHeaderCarrier(metadata.NewIncomingContext(ctx, metadata.Pairs("cookie", cookies[0].Name+"="+cookies[0].Value)))
}

func TestDiaryVisibilityTimelineAndExclusion(t *testing.T) {
	ctx := t.Context()
	ts := NewTestService(t)
	t.Cleanup(ts.Cleanup)
	owner, err := ts.CreateRegularUser(ctx, "diary-timeline-owner")
	require.NoError(t, err)
	ownerCtx := ts.CreateUserContext(ctx, owner.ID)
	unlocked := directDiaryContext(ownerCtx, t, ts, "diary-password")
	other, err := ts.CreateHostUser(ctx, "diary-timeline-other")
	require.NoError(t, err)
	otherCtx := directDiaryContext(ts.CreateUserContext(ctx, other.ID), t, ts, "other-password")

	create := func(ctx context.Context, id, content, date string, diary bool, visibility apipb.Visibility) *apipb.Memo {
		t.Helper()
		memo, err := ts.Service.CreateMemo(ctx, &apipb.CreateMemoRequest{
			MemoId: id,
			Memo:   &apipb.Memo{Content: content, Diary: &diary, Visibility: visibility, CreateTime: timestamppb.New(mustTime(t, date))},
		})
		require.NoError(t, err)
		return memo
	}

	for _, visibility := range []apipb.Visibility{apipb.Visibility_PUBLIC, apipb.Visibility_PROTECTED, apipb.Visibility_SPACE} {
		_, err := ts.Service.CreateMemo(unlocked, &apipb.CreateMemoRequest{
			Memo: &apipb.Memo{Content: "bad audience", Diary: new(true), Visibility: visibility},
		})
		require.Equal(t, codes.InvalidArgument, status.Code(err))
		require.ErrorContains(t, err, "PRIVATE")
	}
	_, err = ts.Service.CreateMemo(ownerCtx, &apipb.CreateMemoRequest{
		Memo: &apipb.Memo{Content: "locked writer", Diary: new(true)},
	})
	require.Equal(t, codes.Unauthenticated, status.Code(err))

	regular := create(ownerCtx, "ordinary-entry", "regular memo #ordinary", "2026-12-03T09:00:00Z", false, apipb.Visibility_PUBLIC)
	newest := create(unlocked, "diary-newest", "diary newest #work", "2026-12-03T00:15:00Z", true, apipb.Visibility_VISIBILITY_UNSPECIFIED)
	middle := create(unlocked, "diary-middle", "diary middle #work #home", "2026-12-02T17:00:00Z", true, apipb.Visibility_PRIVATE)
	older := create(unlocked, "diary-older", "diary older #home", "2026-12-01T08:30:00Z", true, apipb.Visibility_PRIVATE)
	previous := create(unlocked, "diary-previous", "diary previous #old", "2026-12-01T07:59:59Z", true, apipb.Visibility_PRIVATE)
	foreign := create(otherCtx, "diary-foreign", "diary other #foreign", "2026-12-03T05:00:00Z", true, apipb.Visibility_PRIVATE)
	require.True(t, newest.GetDiary())
	require.Equal(t, apipb.Visibility_PRIVATE, newest.Visibility)
	_, err = ts.Service.UpdateMemo(unlocked, &apipb.UpdateMemoRequest{
		Memo: &apipb.Memo{Name: newest.Name, Visibility: apipb.Visibility_PUBLIC}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"visibility"}},
	})
	require.Equal(t, codes.InvalidArgument, status.Code(err))
	require.ErrorContains(t, err, "PRIVATE")
	updated, err := ts.Service.UpdateMemo(unlocked, &apipb.UpdateMemoRequest{
		Memo: &apipb.Memo{Name: newest.Name, Content: "diary revised #work"}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"content"}},
	})
	require.NoError(t, err)
	require.Equal(t, apipb.Visibility_PRIVATE, updated.Visibility)
	require.True(t, updated.GetDiary())

	_, err = ts.Service.GetMemo(ownerCtx, &apipb.GetMemoRequest{Name: newest.Name})
	require.Equal(t, codes.Unauthenticated, status.Code(err))
	_, err = ts.Service.GetMemo(otherCtx, &apipb.GetMemoRequest{Name: newest.Name})
	require.Equal(t, codes.NotFound, status.Code(err), "an admin cannot read another user's diary")
	_, err = ts.Service.GetMemo(unlocked, &apipb.GetMemoRequest{Name: foreign.Name})
	require.Equal(t, codes.NotFound, status.Code(err))
	_, err = ts.Service.CreateMemoShare(unlocked, &apipb.CreateMemoShareRequest{Parent: newest.Name})
	require.Equal(t, codes.NotFound, status.Code(err))

	for _, viewer := range []context.Context{ownerCtx, unlocked} {
		feed, err := ts.Service.ListMemos(viewer, &apipb.ListMemosRequest{})
		require.NoError(t, err)
		require.Equal(t, []string{regular.Name}, diaryMemoNames(feed.Memos))
		search, err := ts.Service.ListMemos(viewer, &apipb.ListMemosRequest{Filter: `content.contains("diary") || "work" in tags`})
		require.NoError(t, err)
		require.Empty(t, search.Memos)
		stats, err := ts.Service.GetUserStats(viewer, &apipb.GetUserStatsRequest{Name: "users/" + owner.Username})
		require.NoError(t, err)
		require.EqualValues(t, 1, stats.TotalMemoCount)
		require.Equal(t, map[string]int32{"ordinary": 1}, stats.TagCounts)
	}

	archive := exportArchive(t, ts, owner)
	require.Len(t, archive.Memos, 1)
	require.Equal(t, "ordinary-entry", archive.Memos[0].UID)

	request := &apipb.ListDiaryMemosRequest{Month: "2026-12", PageSize: 2, TimeZone: "America/Los_Angeles"}
	locked, err := ts.Service.ListDiaryMemos(ownerCtx, request)
	require.Equal(t, codes.Unauthenticated, status.Code(err))
	require.Nil(t, locked)
	first, err := ts.Service.ListDiaryMemos(unlocked, request)
	require.NoError(t, err)
	require.Equal(t, []string{newest.Name, middle.Name}, diaryMemoNames(first.Memos))
	require.Equal(t, []string{"2026-12-01", "2026-12-02"}, first.Dates)
	require.Equal(t, []string{"home", "work"}, first.Tags)
	require.Equal(t, map[string]int32{"2026-12-01": 1, "2026-12-02": 2}, first.DateCounts)
	require.Equal(t, map[string]int32{"home": 2, "work": 2}, first.TagCounts)
	require.NotEmpty(t, first.NextPageToken)
	request.PageToken = first.NextPageToken
	second, err := ts.Service.ListDiaryMemos(unlocked, request)
	require.NoError(t, err)
	require.Equal(t, []string{older.Name}, diaryMemoNames(second.Memos))
	require.Empty(t, second.NextPageToken)
	require.Equal(t, first.Dates, second.Dates)
	require.Equal(t, first.Tags, second.Tags)
	require.Equal(t, first.DateCounts, second.DateCounts)
	require.Equal(t, first.TagCounts, second.TagCounts)

	request.PageToken = ""
	request.Date, request.Tag = "2026-12-02", "home"
	filtered, err := ts.Service.ListDiaryMemos(unlocked, request)
	require.NoError(t, err)
	require.Equal(t, []string{middle.Name}, diaryMemoNames(filtered.Memos))
	require.Equal(t, first.Dates, filtered.Dates)
	require.Equal(t, first.Tags, filtered.Tags)
	request.Tag = ""
	request.Filter = `content.contains("revised") || content.contains("ordinary") || content.contains("other")`
	view, err := ts.Service.ListDiaryMemos(unlocked, request)
	require.NoError(t, err)
	require.Equal(t, []string{newest.Name}, diaryMemoNames(view.Memos))
	require.Equal(t, first.DateCounts, view.DateCounts)
	require.Equal(t, first.TagCounts, view.TagCounts)
	request.Tag = "home"
	view, err = ts.Service.ListDiaryMemos(unlocked, request)
	require.NoError(t, err)
	require.Empty(t, view.Memos)
	request.Filter, request.Tag = "", "home"
	request.Date = "2026-12-03"
	empty, err := ts.Service.ListDiaryMemos(unlocked, request)
	require.NoError(t, err)
	require.Empty(t, empty.Memos)
	require.Empty(t, empty.NextPageToken)
	request.Month, request.Date, request.Tag = "2026-11", "", ""
	november, err := ts.Service.ListDiaryMemos(unlocked, request)
	require.NoError(t, err)
	require.Equal(t, []string{previous.Name}, diaryMemoNames(november.Memos))
	require.Equal(t, []string{"2026-11-30"}, november.Dates)
	for _, invalid := range []*apipb.ListDiaryMemosRequest{
		{Month: "2026-13"}, {Date: "2026-12-32"}, {PageToken: "!"}, {TimeZone: "bad/zone"}, {Filter: "unknown_field == true"},
	} {
		_, err := ts.Service.ListDiaryMemos(unlocked, invalid)
		require.Equal(t, codes.InvalidArgument, status.Code(err))
	}

	comment, err := ts.Service.CreateMemo(ownerCtx, &apipb.CreateMemoRequest{
		Memo: &apipb.Memo{Content: "ordinary comment", Parent: &regular.Name},
	})
	require.NoError(t, err)
	share, err := ts.Service.CreateMemoShare(ownerCtx, &apipb.CreateMemoShareRequest{Parent: regular.Name})
	require.NoError(t, err)
	converted, err := ts.Service.UpdateMemo(unlocked, &apipb.UpdateMemoRequest{
		Memo: &apipb.Memo{Name: regular.Name, Diary: new(true)}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"diary"}},
	})
	require.NoError(t, err)
	require.True(t, converted.GetDiary())
	require.Equal(t, apipb.Visibility_PRIVATE, converted.Visibility)
	ordinaryComment, err := ts.Service.GetMemo(unlocked, &apipb.GetMemoRequest{Name: comment.Name})
	require.NoError(t, err)
	require.Empty(t, ordinaryComment.GetParent(), "ordinary comments cannot surface a diary parent")
	_, err = ts.Service.GetSharedMemo(ctx, &apipb.GetSharedMemoRequest{ShareToken: share.Name[strings.LastIndex(share.Name, "/")+1:]})
	require.Equal(t, codes.NotFound, status.Code(err))
	_, err = ts.Service.DeleteMemo(ownerCtx, &apipb.DeleteMemoRequest{Name: newest.Name})
	require.Equal(t, codes.Unauthenticated, status.Code(err))
	_, err = ts.Service.DeleteMemo(unlocked, &apipb.DeleteMemoRequest{Name: newest.Name})
	require.NoError(t, err)
	_, err = ts.Service.GetMemo(unlocked, &apipb.GetMemoRequest{Name: newest.Name})
	require.Equal(t, codes.NotFound, status.Code(err))
}

func diaryMemoNames(memos []*apipb.Memo) []string {
	names := make([]string, 0, len(memos))
	for _, memo := range memos {
		names = append(names, memo.Name)
	}
	return names
}

func TestDiaryConnectAndRESTCookies(t *testing.T) {
	ctx := t.Context()
	ts := NewTestService(t)
	t.Cleanup(ts.Cleanup)
	user := createPasswordUser(ctx, t, ts, "diary-transport-owner", "account-password")
	mux := http.NewServeMux()
	apiHandler, err := ts.Service.NewHandler(ctx)
	require.NoError(t, err)
	mux.Handle("/", apiHandler)
	fileserver.NewFileServerService(ts.Profile, ts.Store, ts.Secret).RegisterRoutes(mux, apiHandler)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	jar, err := cookiejar.New(nil)
	require.NoError(t, err)
	client := &http.Client{Jar: jar}
	authClient := apiconnect.NewAuthServiceClient(client, server.URL)
	signedIn, err := authClient.SignIn(ctx, connect.NewRequest(&apipb.SignInRequest{
		Credentials: &apipb.SignInRequest_PasswordCredentials_{
			PasswordCredentials: &apipb.SignInRequest_PasswordCredentials{Username: user.Username, Password: "account-password"},
		},
	}))
	require.NoError(t, err)
	bearer := "Bearer " + signedIn.Msg.AccessToken
	diaryClient := apiconnect.NewDiaryServiceClient(client, server.URL)

	_, err = diaryClient.GetDiaryStatus(ctx, connect.NewRequest(&apipb.GetDiaryStatusRequest{}))
	require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
	set := connect.NewRequest(&apipb.SetDiaryPasswordRequest{Password: "initial"})
	set.Header().Set("Authorization", bearer)
	_, err = diaryClient.SetDiaryPassword(ctx, set)
	require.NoError(t, err)
	statusRequest := connect.NewRequest(&apipb.GetDiaryStatusRequest{})
	statusRequest.Header().Set("Authorization", bearer)
	locked, err := diaryClient.GetDiaryStatus(ctx, statusRequest)
	require.NoError(t, err)
	require.True(t, locked.Msg.Enabled)
	require.False(t, locked.Msg.Unlocked)

	wrong := connect.NewRequest(&apipb.VerifyDiaryPasswordRequest{Password: "wrong"})
	wrong.Header().Set("Authorization", bearer)
	_, err = diaryClient.VerifyDiaryPassword(ctx, wrong)
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))

	type restResponse struct {
		status  int
		cookies []*http.Cookie
		header  http.Header
		body    []byte
	}
	rest := func(method, path string, body io.Reader, rawCookie *http.Cookie) restResponse {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, method, server.URL+path, body)
		require.NoError(t, err)
		req.Header.Set("Authorization", bearer)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if rawCookie != nil {
			req.AddCookie(rawCookie)
		}
		response, err := client.Do(req)
		require.NoError(t, err)
		defer response.Body.Close()
		data, err := io.ReadAll(response.Body)
		require.NoError(t, err)
		return restResponse{status: response.StatusCode, cookies: response.Cookies(), header: response.Header, body: data}
	}

	// REST sets a standard browser cookie, and Connect reads it from the same jar.
	verification := rest(http.MethodPost, "/api/diary:verify", strings.NewReader(`{"password":"initial"}`), nil)
	require.Equal(t, http.StatusOK, verification.status)
	cookie := requireDiaryCookie(t, verification.cookies)
	require.True(t, cookie.HttpOnly)
	require.Equal(t, http.SameSiteLaxMode, cookie.SameSite)
	require.Equal(t, "/", cookie.Path)
	require.WithinDuration(t, time.Now().Add(30*time.Minute), cookie.Expires, 3*time.Second)

	wireStatus := rest(http.MethodGet, "/api/diary/status", nil, nil)
	require.Equal(t, http.StatusOK, wireStatus.status)
	var payload map[string]bool
	require.NoError(t, json.Unmarshal(wireStatus.body, &payload))
	require.Equal(t, map[string]bool{"enabled": true, "unlocked": true}, payload)

	memoClient := apiconnect.NewMemoServiceClient(client, server.URL)
	createAttachment := connect.NewRequest(&apipb.CreateAttachmentRequest{
		AttachmentId: "diary-transport-file",
		Attachment:   &apipb.Attachment{Filename: "diary.txt", Type: "text/plain", Content: []byte("private attachment")},
	})
	createAttachment.Header().Set("Authorization", bearer)
	attachmentClient := apiconnect.NewAttachmentServiceClient(client, server.URL)
	attachment, err := attachmentClient.CreateAttachment(ctx, createAttachment)
	require.NoError(t, err)

	create := connect.NewRequest(&apipb.CreateMemoRequest{
		Memo: &apipb.Memo{Content: "transport entry #private", Diary: new(true), Attachments: []*apipb.Attachment{{Name: attachment.Msg.Name}}},
	})
	create.Header().Set("Authorization", bearer)
	_, err = memoClient.CreateMemo(ctx, create)
	require.NoError(t, err)
	list := connect.NewRequest(&apipb.ListDiaryMemosRequest{})
	list.Header().Set("Authorization", bearer)
	page, err := diaryClient.ListDiaryMemos(ctx, list)
	require.NoError(t, err)
	require.Len(t, page.Msg.Memos, 1)
	require.Len(t, page.Msg.Memos[0].Attachments, 1)
	refreshed := requireDiaryCookie(t, (&http.Response{Header: page.Header()}).Cookies())
	require.False(t, refreshed.Expires.Before(cookie.Expires))

	filePath := "/file/" + attachment.Msg.Name
	file := rest(http.MethodGet, filePath, nil, nil)
	require.Equal(t, http.StatusOK, file.status)
	require.Equal(t, "true", file.header.Get("X-Memos-Diary"))
	require.Equal(t, "private attachment", string(file.body))
	library := connect.NewRequest(&apipb.ListAttachmentsRequest{})
	library.Header().Set("Authorization", bearer)
	publicLibrary, err := attachmentClient.ListAttachments(ctx, library)
	require.NoError(t, err)
	require.Empty(t, publicLibrary.Msg.Attachments)

	lock := connect.NewRequest(&apipb.LockDiaryRequest{})
	lock.Header().Set("Authorization", bearer)
	lockedResponse, err := diaryClient.LockDiary(ctx, lock)
	require.NoError(t, err)
	require.Negative(t, requireDiaryCookie(t, (&http.Response{Header: lockedResponse.Header()}).Cookies()).MaxAge)
	replayed := rest(http.MethodGet, "/api/diary/memos", nil, refreshed)
	require.Equal(t, http.StatusUnauthorized, replayed.status)
	require.Equal(t, http.StatusUnauthorized, rest(http.MethodGet, filePath, nil, nil).status)

	verify := connect.NewRequest(&apipb.VerifyDiaryPasswordRequest{Password: "initial"})
	verify.Header().Set("Authorization", bearer)
	unlocked, err := diaryClient.VerifyDiaryPassword(ctx, verify)
	require.NoError(t, err)
	fresh := requireDiaryCookie(t, (&http.Response{Header: unlocked.Header()}).Cookies())
	signOut := connect.NewRequest(&apipb.SignOutRequest{})
	signOut.Header().Set("Authorization", bearer)
	signedOut, err := authClient.SignOut(ctx, signOut)
	require.NoError(t, err)
	cleared := (&http.Response{Header: signedOut.Header()}).Cookies()
	require.Len(t, cleared, 2)
	require.Negative(t, requireDiaryCookie(t, cleared).MaxAge)
	webURL, err := url.Parse(server.URL)
	require.NoError(t, err)
	require.Empty(t, jar.Cookies(webURL))
	require.Equal(t, http.StatusUnauthorized, rest(http.MethodGet, "/api/diary/memos", nil, fresh).status)
}

func requireDiaryCookie(t *testing.T, cookies []*http.Cookie) *http.Cookie {
	t.Helper()
	for _, cookie := range cookies {
		if cookie.Name == auth.DiaryCookieName {
			return cookie
		}
	}
	t.Fatal("no diary cookie in response")
	return nil
}

func TestDiaryPasswordAttemptsAreRateLimited(t *testing.T) {
	ctx := withClientIP(t.Context(), "203.0.113.19")
	ts := NewTestService(t)
	t.Cleanup(ts.Cleanup)
	user := createPasswordUser(ctx, t, ts, "diary-rate-owner", "account-password")
	userCtx := directDiaryContext(ts.CreateUserContext(ctx, user.ID), t, ts, "diary-password")
	ts.Service.RateLimiter = ratelimit.NewMemoryLimiter(limitedPolicy(ratelimit.ScopeSignInAccount, 2))
	for range 2 {
		_, err := ts.Service.VerifyDiaryPassword(userCtx, &apipb.VerifyDiaryPasswordRequest{Password: "wrong"})
		require.Equal(t, codes.PermissionDenied, status.Code(err))
	}
	_, err := ts.Service.VerifyDiaryPassword(userCtx, &apipb.VerifyDiaryPasswordRequest{Password: "diary-password"})
	requireRateLimited(t, err, ratelimit.ScopeSignInAccount)
	require.NoError(t, passwordSignIn(ctx, ts, user.Username, "account-password"), "diary attempts use a separate counter")
}

func TestDiaryMutationWebhooksExcludeEntries(t *testing.T) {
	ctx := t.Context()
	ts := NewTestService(t)
	t.Cleanup(ts.Cleanup)
	user, err := ts.CreateRegularUser(ctx, "diary-webhook-owner")
	require.NoError(t, err)
	ownerCtx := directDiaryContext(ts.CreateUserContext(ctx, user.ID), t, ts, "diary-password")
	received := make(chan []byte, 8)
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		received <- body
		_, _ = fmt.Fprint(w, `{"code":0}`)
	}))
	t.Cleanup(receiver.Close)
	host, _, err := net.SplitHostPort(receiver.Listener.Addr().String())
	require.NoError(t, err)
	require.NoError(t, webhook.ConfigurePrivateDestinationAllowlist([]string{host}))
	t.Cleanup(func() { require.NoError(t, webhook.ConfigurePrivateDestinationAllowlist(nil)) })
	_, err = ts.Service.CreateUserWebhook(ownerCtx, &apipb.CreateUserWebhookRequest{
		Parent:  "users/" + user.Username,
		Webhook: &apipb.UserWebhook{DisplayName: "diary capture", Url: receiver.URL},
	})
	require.NoError(t, err)
	secret, err := ts.Service.CreateMemo(ownerCtx, &apipb.CreateMemoRequest{Memo: &apipb.Memo{Content: "diary secret", Diary: new(true)}})
	require.NoError(t, err)
	_, err = ts.Service.UpdateMemo(ownerCtx, &apipb.UpdateMemoRequest{
		Memo: &apipb.Memo{Name: secret.Name, Content: "edited diary secret"}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"content"}},
	})
	require.NoError(t, err)
	_, err = ts.Service.DeleteMemo(ownerCtx, &apipb.DeleteMemoRequest{Name: secret.Name})
	require.NoError(t, err)
	ordinary, err := ts.Service.CreateMemo(ownerCtx, &apipb.CreateMemoRequest{Memo: &apipb.Memo{Content: "ordinary webhook"}})
	require.NoError(t, err)

	select {
	case body := <-received:
		require.Contains(t, string(body), ordinary.Name)
		require.NotContains(t, string(body), secret.Name)
	case <-time.After(3 * time.Second):
		t.Fatal("ordinary webhook was not delivered")
	}
	select {
	case body := <-received:
		t.Fatalf("unexpected additional webhook: %s", body)
	case <-time.After(200 * time.Millisecond):
	}
}
