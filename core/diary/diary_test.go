package diary

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"

	"github.com/usememos/memos/store"
	teststore "github.com/usememos/memos/store/test"
)

func TestPasswordStateMachine(t *testing.T) {
	ctx := t.Context()
	st := teststore.NewTestingStore(ctx, t)
	t.Cleanup(func() { require.NoError(t, st.Close()) })
	accountHash, err := bcrypt.GenerateFromPassword([]byte("account-password"), bcrypt.MinCost)
	require.NoError(t, err)
	user, err := st.CreateUser(ctx, &store.User{Role: store.RoleUser, Username: "diary-owner", Email: "owner@example.com", PasswordHash: string(accountHash)})
	require.NoError(t, err)
	svc := New(st, "test-secret")
	now := time.Date(2026, 12, 12, 11, 0, 0, 0, time.UTC)
	expectStatus := func(token string, enabled, unlocked bool) {
		t.Helper()
		gotEnabled, gotUnlocked, err := svc.Status(ctx, user.ID, token, now)
		require.NoError(t, err)
		require.Equal(t, enabled, gotEnabled)
		require.Equal(t, unlocked, gotUnlocked)
	}

	expectStatus("", false, false)
	_, err = svc.Verify(ctx, user.ID, "initial", now)
	require.ErrorIs(t, err, ErrDisabled)
	require.ErrorIs(t, svc.ResetPassword(ctx, user, "account-password", "reset"), ErrNoPassword)
	require.ErrorIs(t, svc.SetPassword(ctx, user.ID, "", ""), ErrPasswordLength)
	require.NoError(t, svc.SetPassword(ctx, user.ID, "", "initial"))
	expectStatus("", true, false)
	setting, err := svc.setting(ctx, user.ID)
	require.NoError(t, err)
	require.NotEqual(t, "initial", setting.GetPasswordHash())
	require.NoError(t, bcrypt.CompareHashAndPassword([]byte(setting.GetPasswordHash()), []byte("initial")))

	first, err := svc.Verify(ctx, user.ID, "initial", now)
	require.NoError(t, err)
	expectStatus(first.Token, true, true)
	require.ErrorIs(t, svc.SetPassword(ctx, user.ID, "wrong", "changed"), ErrPassword)
	expectStatus(first.Token, true, true)
	require.NoError(t, svc.SetPassword(ctx, user.ID, "initial", "changed"))
	expectStatus(first.Token, true, false)
	_, err = svc.Verify(ctx, user.ID, "initial", now)
	require.ErrorIs(t, err, ErrPassword)

	previous, err := svc.Verify(ctx, user.ID, "changed", now)
	require.NoError(t, err)
	require.ErrorIs(t, svc.ResetPassword(ctx, user, "changed", "after-reset"), ErrPassword)
	expectStatus(previous.Token, true, true)
	require.NoError(t, svc.ResetPassword(ctx, user, "account-password", "after-reset"))
	expectStatus(previous.Token, true, false)
	reset, err := svc.Verify(ctx, user.ID, "after-reset", now)
	require.NoError(t, err)

	memo, err := st.CreateMemo(ctx, &store.Memo{
		UID: "diary-retained", CreatorID: user.ID, Diary: true, Visibility: store.Private, Content: "retained entry",
	})
	require.NoError(t, err)
	require.NoError(t, svc.Disable(ctx, user.ID))
	expectStatus(reset.Token, false, false)
	_, err = svc.Verify(ctx, user.ID, "after-reset", now)
	require.ErrorIs(t, err, ErrDisabled)
	require.ErrorIs(t, svc.SetPassword(ctx, user.ID, "", "other"), ErrPassword)
	require.NoError(t, svc.ResetPassword(ctx, user, "account-password", "recovered"))
	expectStatus(reset.Token, false, false)
	require.NoError(t, svc.SetPassword(ctx, user.ID, "recovered", "enabled-again"))
	expectStatus(reset.Token, true, false)
	fresh, err := svc.Verify(ctx, user.ID, "enabled-again", now)
	require.NoError(t, err)
	expectStatus(fresh.Token, true, true)
	retained, err := st.GetMemo(ctx, &store.FindMemo{ID: &memo.ID, DiaryScope: store.DiaryOnly})
	require.NoError(t, err)
	require.Equal(t, "retained entry", retained.Content)
}

func TestUnlockSessionSlidingExpiryAndRevocation(t *testing.T) {
	ctx := t.Context()
	st := teststore.NewTestingStore(ctx, t)
	t.Cleanup(func() { require.NoError(t, st.Close()) })
	user, err := st.CreateUser(ctx, &store.User{Role: store.RoleUser, Username: "sliding-owner", Email: "sliding@example.com"})
	require.NoError(t, err)
	other, err := st.CreateUser(ctx, &store.User{Role: store.RoleUser, Username: "sliding-other", Email: "other@example.com"})
	require.NoError(t, err)
	svc := New(st, "instance-secret")
	require.NoError(t, svc.SetPassword(ctx, user.ID, "", "diary-password"))
	require.NoError(t, svc.SetPassword(ctx, other.ID, "", "diary-password"))
	start := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	session, err := svc.Verify(ctx, user.ID, "diary-password", start)
	require.NoError(t, err)
	require.Equal(t, start.Add(30*time.Minute), session.ExpiresAt)

	for _, token := range []string{"", "malformed", session.Token + "a"} {
		invalid, err := svc.Refresh(ctx, user.ID, token, start)
		require.NoError(t, err)
		require.Empty(t, invalid.Token)
	}
	invalid, err := svc.Refresh(ctx, other.ID, session.Token, start)
	require.NoError(t, err)
	require.Empty(t, invalid.Token)

	lastRead := start.Add(29 * time.Minute)
	next, err := svc.Refresh(ctx, user.ID, session.Token, lastRead)
	require.NoError(t, err)
	require.NotEmpty(t, next.Token)
	require.NotEqual(t, session.Token, next.Token)
	require.Equal(t, lastRead.Add(30*time.Minute), next.ExpiresAt)

	expired, err := svc.Refresh(ctx, user.ID, session.Token, session.ExpiresAt)
	require.NoError(t, err)
	require.Empty(t, expired.Token, "the original credential expires at its original deadline")
	_, unlocked, err := svc.Status(ctx, user.ID, next.Token, session.ExpiresAt)
	require.NoError(t, err)
	require.True(t, unlocked)
	_, unlocked, err = svc.Status(ctx, user.ID, next.Token, next.ExpiresAt)
	require.NoError(t, err)
	require.False(t, unlocked)

	require.NoError(t, svc.Lock(ctx, user.ID, next.Token, lastRead))
	replayed, err := svc.Refresh(ctx, user.ID, next.Token, lastRead)
	require.NoError(t, err)
	require.Empty(t, replayed.Token)
	renewed, err := svc.Verify(ctx, user.ID, "diary-password", lastRead)
	require.NoError(t, err)
	require.NotEmpty(t, renewed.Token)
	require.NotEqual(t, next.Token, renewed.Token)
}
