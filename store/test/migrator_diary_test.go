package test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/usememos/memos/store"
)

func dropDiaryColumn(ctx context.Context, t *testing.T, ts *store.Store, driver string) {
	t.Helper()
	stmt := "ALTER TABLE memo DROP COLUMN diary"
	if driver == "mysql" {
		if variant, err := getMySQLVariant(); err == nil && variant == "mariadb" {
			stmt = "ALTER TABLE memo DROP CONSTRAINT memo_diary_private, DROP COLUMN diary"
		} else {
			stmt = "ALTER TABLE memo DROP CHECK memo_diary_private, DROP COLUMN diary"
		}
	}
	_, err := ts.GetDriver().GetDB().ExecContext(ctx, stmt)
	require.NoError(t, err)
}

// TestMemoDiarySchema exercises the same data and constraint on fresh and upgraded databases.
func TestMemoDiarySchema(t *testing.T) {
	t.Parallel()
	for _, setup := range []string{"fresh", "upgraded"} {
		t.Run(setup, func(t *testing.T) {
			ctx := context.Background()
			ts := NewTestingStore(ctx, t)
			t.Cleanup(func() { require.NoError(t, ts.Close()) })
			user, err := createTestingHostUser(ctx, ts)
			require.NoError(t, err)
			regular, err := ts.CreateMemo(ctx, &store.Memo{UID: "regular-note", CreatorID: user.ID, Content: "preserved", Visibility: store.Public})
			require.NoError(t, err)
			if setup == "upgraded" {
				dropDiaryColumn(ctx, t, ts, getDriverFromEnv())
				setSchemaVersion(ctx, t, ts, "26.11.1")
				require.NoError(t, ts.Migrate(ctx))
				require.NoError(t, ts.Migrate(ctx), "upgrades are safe to restart")
			}

			entry, err := ts.CreateMemo(ctx, &store.Memo{UID: "diary-note", CreatorID: user.ID, Content: "private", Visibility: store.Private, Diary: true})
			require.NoError(t, err)
			memos, err := ts.ListMemos(ctx, &store.FindMemo{CreatorID: &user.ID})
			require.NoError(t, err)
			require.Len(t, memos, 1)
			require.Equal(t, regular.ID, memos[0].ID)
			require.Equal(t, "preserved", memos[0].Content)
			require.False(t, memos[0].Diary)

			memos, err = ts.ListMemos(ctx, &store.FindMemo{CreatorID: &user.ID, DiaryScope: store.DiaryOnly})
			require.NoError(t, err)
			require.Len(t, memos, 1)
			require.Equal(t, entry.ID, memos[0].ID)
			require.True(t, memos[0].Diary)
			require.Error(t, ts.UpdateMemo(ctx, &store.UpdateMemo{ID: entry.ID, Visibility: new(store.Public)}))
			require.Error(t, ts.UpdateMemo(ctx, &store.UpdateMemo{ID: regular.ID, Diary: new(true)}))
			require.NoError(t, ts.UpdateMemo(ctx, &store.UpdateMemo{ID: regular.ID, Diary: new(true), Visibility: new(store.Private)}))
			require.NoError(t, ts.UpdateMemo(ctx, &store.UpdateMemo{ID: entry.ID, Diary: new(false)}))
			memos, err = ts.ListMemos(ctx, &store.FindMemo{CreatorID: &user.ID, DiaryScope: store.DiaryOnly})
			require.NoError(t, err)
			require.Len(t, memos, 1)
			require.Equal(t, regular.ID, memos[0].ID)
		})
	}
}
