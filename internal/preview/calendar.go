package preview

import (
	"fmt"
	"strings"
	"time"

	"github.com/davidmolnarnet/firproject/internal/content"
)

type calendarData struct {
	Month, Label, Previous, Next string
	Weeks                        [][]calendarDay
	Entries                      int
}

type calendarDay struct {
	Number  int
	Date    string
	Today   bool
	Entries []calendarEntry
}

type calendarEntry struct {
	ID, Title, Path, Kind, Detail string
}

type calendarSpan struct {
	calendarEntry
	start, finish time.Time
}

func calendarMonth(value string, now time.Time) (time.Time, error) {
	if value == "" {
		value = now.UTC().Format("2006-01")
	}
	month, err := time.Parse("2006-01", value)
	if err != nil {
		return time.Time{}, fmt.Errorf("month must use YYYY-MM")
	}
	return month, nil
}

// buildCalendar consumes validated content. Events use UTC, with exclusive end times.
func buildCalendar(project content.Document, value string, now time.Time) (calendarData, error) {
	month, err := calendarMonth(value, now)
	if err != nil {
		return calendarData{}, err
	}
	data := calendarData{Month: month.Format("2006-01"), Label: month.Format("January 2006")}
	previous, next := month.AddDate(0, -1, 0), month.AddDate(0, 1, 0)
	if previous.Year() >= 0 {
		data.Previous = previous.Format("2006-01")
	}
	if next.Year() <= 9999 {
		data.Next = next.Format("2006-01")
	}
	var spans []calendarSpan
	var visit func(content.Document, []string) error
	visit = func(item content.Document, parents []string) error {
		if item.Type == "comment" || item.Type == "attachment" {
			return nil
		}
		entry := calendarEntry{ID: item.ID, Title: item.Title, Path: strings.Join(parents, " / ")}
		if item.PlannedStart != "" || item.PlannedFinish != "" {
			start, finish := item.PlannedStart, item.PlannedFinish
			detail := "Planned: " + start + " to " + finish
			if start == "" {
				start, detail = finish, "Planned finish: "+finish
			}
			if finish == "" {
				finish, detail = start, "Planned start: "+start
			}
			left, err := time.Parse("2006-01-02", start)
			if err != nil {
				return fmt.Errorf("invalid planned start: %w", err)
			}
			right, err := time.Parse("2006-01-02", finish)
			if err != nil || right.Before(left) {
				return fmt.Errorf("invalid planned finish for %s", item.ID)
			}
			planned := entry
			planned.Kind, planned.Detail = "planned", detail
			spans = append(spans, calendarSpan{calendarEntry: planned, start: left, finish: right.AddDate(0, 0, 1)})
		}
		if item.Due != "" {
			date, err := time.Parse("2006-01-02", item.Due)
			if err != nil {
				return fmt.Errorf("invalid deadline: %w", err)
			}
			deadline := entry
			deadline.Kind, deadline.Detail = "deadline", "Deadline: "+item.Due
			if item.Type == "milestone" {
				deadline.Kind, deadline.Detail = "milestone", "Milestone: "+item.Due
			}
			spans = append(spans, calendarSpan{calendarEntry: deadline, start: date, finish: date.AddDate(0, 0, 1)})
		}
		if item.Type == "event" {
			start, err := time.Parse(time.RFC3339, item.Start)
			if err != nil {
				return fmt.Errorf("invalid event start: %w", err)
			}
			finish, err := time.Parse(time.RFC3339, item.End)
			if err != nil || !finish.After(start) {
				return fmt.Errorf("invalid event end for %s", item.ID)
			}
			event := entry
			event.Kind = "event"
			event.Detail = start.UTC().Format("2006-01-02 15:04:05") + " to " +
				finish.UTC().Format("2006-01-02 15:04:05") + " UTC"
			spans = append(spans, calendarSpan{calendarEntry: event, start: start.UTC(), finish: finish.UTC()})
		}
		path := append(append([]string(nil), parents...), item.Title)
		for _, child := range item.Children {
			if err := visit(child, path); err != nil {
				return err
			}
		}
		return nil
	}
	if err := visit(project, nil); err != nil {
		return calendarData{}, err
	}
	offset := (int(month.Weekday()) + 6) % 7
	var days []calendarDay
	days = append(days, make([]calendarDay, offset)...)
	for date := month; date.Before(next); date = date.AddDate(0, 0, 1) {
		day := calendarDay{
			Number: date.Day(), Date: date.Format("2006-01-02"),
			Today: date.Format("2006-01-02") == now.UTC().Format("2006-01-02"),
		}
		for _, span := range spans {
			if span.start.Before(date.AddDate(0, 0, 1)) && span.finish.After(date) {
				day.Entries = append(day.Entries, span.calendarEntry)
				data.Entries++
			}
		}
		days = append(days, day)
	}
	for len(days)%7 != 0 {
		days = append(days, calendarDay{})
	}
	for i := 0; i < len(days); i += 7 {
		data.Weeks = append(data.Weeks, days[i:i+7])
	}
	return data, nil
}
