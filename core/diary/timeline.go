package diary

import (
	"context"
	"strconv"
	"time"

	"github.com/pkg/errors"

	"github.com/usememos/memos/store"
)

const (
	dateLayout  = "2006-01-02"
	monthLayout = "2006-01"
)

// TimelineQuery filters entries and determines the calendar month to summarize.
type TimelineQuery struct {
	Date, Month, Tag, TimeZone, Filter string
	Limit, Offset                      int
}

// Timeline contains a page of entries and the calendar metadata for the month.
type Timeline struct {
	Memos                 []*store.Memo
	DateCounts, TagCounts map[string]int32
	HasNextPage           bool
}

// ErrCalendar identifies an invalid diary date, month, or time zone.
var ErrCalendar = errors.New("invalid diary calendar filter")

// List returns the diary entries owned by the user after session validation.
func (s *Service) List(ctx context.Context, userID int32, query TimelineQuery, now time.Time) (*Timeline, error) {
	loc := time.UTC
	if query.TimeZone != "" {
		var err error
		loc, err = time.LoadLocation(query.TimeZone)
		if err != nil {
			return nil, errors.Wrap(ErrCalendar, "invalid time zone")
		}
	}
	var day time.Time
	if query.Date != "" {
		var err error
		day, err = time.ParseInLocation(dateLayout, query.Date, loc)
		if err != nil {
			return nil, errors.Wrap(ErrCalendar, "invalid date")
		}
	}
	month := query.Month
	if month == "" && query.Date != "" {
		month = day.Format(monthLayout)
	}
	if month == "" {
		month = now.In(loc).Format(monthLayout)
	}
	start, err := time.ParseInLocation(monthLayout, month, loc)
	if err != nil {
		return nil, errors.Wrap(ErrCalendar, "invalid month")
	}
	end := start.AddDate(0, 1, 0)
	find := store.FindMemo{
		CreatorID: &userID, DiaryScope: store.DiaryOnly,
		Filters: timeFilters(start, end),
	}
	metaFind := find
	metaFind.ExcludeContent = true
	entries, err := s.store.ListMemos(ctx, &metaFind)
	if err != nil {
		return nil, errors.Wrap(err, "list diary calendar entries")
	}
	result := &Timeline{DateCounts: make(map[string]int32), TagCounts: make(map[string]int32)}
	for _, entry := range entries {
		result.DateCounts[time.Unix(entry.CreatedTs, 0).In(loc).Format(dateLayout)]++
		for _, tag := range entry.Payload.GetTags() {
			result.TagCounts[tag]++
		}
	}
	if query.Date != "" {
		if day.Before(start) || !day.Before(end) {
			return result, nil
		}
		find.Filters = timeFilters(day, day.AddDate(0, 0, 1))
	}
	if query.Tag != "" {
		find.Filters = append(find.Filters, strconv.Quote(query.Tag)+" in tags")
	}
	if query.Filter != "" {
		find.Filters = append(find.Filters, query.Filter)
	}
	limit := query.Limit + 1
	find.Limit = &limit
	find.Offset = &query.Offset
	memos, err := s.store.ListMemos(ctx, &find)
	if err != nil {
		return nil, errors.Wrap(err, "list diary memos")
	}
	result.HasNextPage = len(memos) > query.Limit
	result.Memos = memos[:min(len(memos), query.Limit)]
	return result, nil
}

func timeFilters(start, end time.Time) []string {
	return []string{
		"created_ts >= timestamp(" + strconv.FormatInt(start.Unix(), 10) + ")",
		"created_ts < timestamp(" + strconv.FormatInt(end.Unix(), 10) + ")",
	}
}
